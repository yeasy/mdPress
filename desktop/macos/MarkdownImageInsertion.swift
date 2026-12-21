import CryptoKit
import Darwin
import Foundation
import ImageIO
import UniformTypeIdentifiers

/// Only local raster images that the editor can preview are eligible for insertion.
enum MarkdownImageInsertion {
    static let types = [
        "png": "image/png", "jpg": "image/jpeg", "jpeg": "image/jpeg", "gif": "image/gif",
        "webp": "image/webp", "avif": "image/avif", "tif": "image/tiff", "tiff": "image/tiff"
    ]
    static let byteLimit = 16 * 1024 * 1024

    enum Source: Sendable {
        case files([URL])
        case clipboard(String)
    }

    struct Image: Sendable {
        let file: URL
        let path: String
        let alt: String
        var markdown: String { "![\(alt)](\(path))" }
    }

    enum Issue: Error { case invalidImage, batchTooLarge, unavailableFolder }

    static func canInsert(_ urls: [URL]) -> Bool {
        !urls.isEmpty && urls.allSatisfy { $0.isFileURL && types[$0.pathExtension.lowercased()] != nil && !$0.hasDirectoryPath }
    }

    // Foundation shortens /private/var and /private/tmp even after resolving
    // symlinks. Compare the logical paths, but give O_NOFOLLOW_ANY the real
    // POSIX path so it rejects project links without rejecting the system aliases.
    private static func openLocal(_ file: URL, flags: Int32) -> Int32 {
        guard file.isFileURL, let physical = realpath(file.path, nil) else { return -1 }
        defer { free(physical) }
        let actual = URL(fileURLWithFileSystemRepresentation: physical, isDirectory: file.hasDirectoryPath, relativeTo: nil)
        guard actual.standardizedFileURL.path == file.standardizedFileURL.path else { return -1 }
        return open(physical, flags | O_CLOEXEC | O_NOFOLLOW_ANY)
    }

    static func readImage(_ file: URL, mime: String) -> Data? {
        guard !Task.isCancelled else { return nil }
        let fd = openLocal(file, flags: O_RDONLY | O_NONBLOCK)
        guard fd >= 0 else { return nil }
        let handle = FileHandle(fileDescriptor: fd, closeOnDealloc: true)
        defer { try? handle.close() }
        var info = stat()
        guard fstat(fd, &info) == 0, (info.st_mode & S_IFMT) == S_IFREG, info.st_size <= byteLimit,
              let data = try? handle.read(upToCount: byteLimit + 1), imageType(data) == mime else { return nil }
        return data
    }

    private static func imageType(_ data: Data) -> String? {
        guard !data.isEmpty, data.count <= byteLimit,
              let source = CGImageSourceCreateWithData(data as CFData, nil),
              let type = CGImageSourceGetType(source), let mime = UTType(type as String)?.preferredMIMEType,
              let properties = CGImageSourceCopyPropertiesAtIndex(source, 0, nil) as? [CFString: Any],
              let width = properties[kCGImagePropertyPixelWidth] as? Int,
              let height = properties[kCGImagePropertyPixelHeight] as? Int,
              width > 0, height > 0, width <= 32_000_000 / height else { return nil }
        return mime
    }

    struct Destination: Sendable {
        let project: FolderProjectSnapshot
        let document: String

        func insert(_ source: Source) throws -> [Image] {
            guard let file = project.fileURL(for: document), project.item(at: document)?.kind == .markdown else {
                throw Issue.unavailableFolder
            }
            let parent = file.deletingLastPathComponent()
            switch source {
            case .files(let urls):
                guard canInsert(urls) else { throw Issue.invalidImage }
                guard urls.count <= 20 else { throw Issue.batchTooLarge }
                // A damaged file at the end of a drop must not leave all
                // the preceding files copied but unreferenced.
                var remaining = 64 * 1024 * 1024
                let validated = try urls.map { url in
                    try Task.checkCancellation()
                    guard let mime = types[url.pathExtension.lowercased()],
                          let data = readImage(url, mime: mime) else { throw Issue.invalidImage }
                    remaining -= data.count
                    guard remaining >= 0 else { throw Issue.batchTooLarge }
                    return (url, data, mime)
                }
                return try validated.map { url, data, mime in
                    let name = url.deletingPathExtension().lastPathComponent
                    let alt = name.filter { $0.isLetter || $0.isNumber || " -_".contains($0) }
                    if let relative = project.relativePath(of: url), project.fileURL(for: relative) != nil {
                        return image(url, from: parent, alt: alt)
                    }
                    return try copy(data, mime: mime, to: parent, alt: alt)
                }
            case .clipboard(let base64):
                guard base64.utf8.count <= (byteLimit + 2) / 3 * 4,
                      let data = Data(base64Encoded: base64), let mime = imageType(data) else {
                    throw Issue.invalidImage
                }
                return [try copy(data, mime: mime, to: parent, alt: "")]
            }
        }

        private func image(_ file: URL, from parent: URL, alt: String) -> Image {
            let base = parent.pathComponents
            let path = file.pathComponents
            let shared = zip(base, path).prefix(while: ==).count
            let parts = Array(repeating: "..", count: base.count - shared) + path.dropFirst(shared)
            // Encode Markdown delimiters as well as URL controls. Keep the slash separators.
            let allowed = CharacterSet.alphanumerics.union(CharacterSet(charactersIn: "-._~/"))
            let link = parts.joined(separator: "/").addingPercentEncoding(withAllowedCharacters: allowed)!
            return Image(file: file, path: link, alt: alt)
        }

        private func copy(_ data: Data, mime: String, to parent: URL, alt: String) throws -> Image {
            guard let ext = ["png", "jpg", "gif", "webp", "avif", "tiff"].first(where: { types[$0] == mime }) else {
                throw Issue.invalidImage
            }
            try Task.checkCancellation()
            let directory = parent.appendingPathComponent("images", isDirectory: true)
            // Pin both directories. Do not follow a symlink swapped in by
            // a project watcher while the background copy is running.
            let parentFD = openLocal(parent, flags: O_DIRECTORY)
            guard parentFD >= 0 else { throw Issue.unavailableFolder }
            defer { close(parentFD) }
            guard mkdirat(parentFD, "images", 0o755) == 0 || errno == EEXIST else { throw Issue.unavailableFolder }
            let dirFD = openat(parentFD, "images", O_DIRECTORY | O_CLOEXEC | O_NOFOLLOW)
            guard dirFD >= 0 else { throw Issue.unavailableFolder }
            defer { close(dirFD) }
            // Stable names reuse a pasted screenshot or a dropped file, without
            // replacing another image which happens to have the same Finder name.
            let hash = SHA256.hash(data: data).prefix(10).map { String(format: "%02x", $0) }.joined()
            let file = directory.appendingPathComponent("image-\(hash).\(ext)")
            if readImage(file, mime: mime) != data {
                let temporary = ".mdpress-\(UUID().uuidString)"
                let fd = openat(dirFD, temporary, O_WRONLY | O_CLOEXEC | O_CREAT | O_EXCL, 0o644)
                guard fd >= 0 else { throw Issue.unavailableFolder }
                defer { unlinkat(dirFD, temporary, 0) }
                let output = FileHandle(fileDescriptor: fd, closeOnDealloc: true)
                try output.write(contentsOf: data)
                try output.close()
                try Task.checkCancellation()
                guard renameatx_np(dirFD, temporary, dirFD, file.lastPathComponent, UInt32(RENAME_EXCL)) == 0 ||
                        readImage(file, mime: mime) == data else { throw Issue.unavailableFolder }
            }
            return image(file, from: parent, alt: alt)
        }
    }
}

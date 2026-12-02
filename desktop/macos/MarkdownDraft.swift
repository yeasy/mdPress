import Foundation

struct MarkdownDraft: Sendable {
    enum Issue: Error {
        case unsupportedEncoding, tooLarge, changedOnDisk, invalidLocation
    }

    var text: String
    private var savedText: String
    private let hasBOM: Bool
    private let usesCRLF: Bool
    private static let bom: [UInt8] = [0xEF, 0xBB, 0xBF]
    private static let byteLimit = 8 * 1024 * 1024

    var isDirty: Bool { !text.utf8.elementsEqual(savedText.utf8) }
    var supportsLivePreview: Bool { usesCRLF || !savedText.utf8.contains(13) }
    var liveText: String { usesCRLF ? text.replacingOccurrences(of: "\r\n", with: "\n") : text }

    mutating func updateFromLivePreview(_ value: String) {
        text = usesCRLF ? value.replacingOccurrences(of: "\n", with: "\r\n") : value
    }

    func liveSearch(_ request: FolderSearchRequest) -> FolderSearchRequest {
        guard usesCRLF, let range = request.hit.range(in: text) else { return request }
        let source = text as NSString
        let prefix = source.substring(to: range.location).replacingOccurrences(of: "\r\n", with: "\n")
        let match = source.substring(with: range).replacingOccurrences(of: "\r\n", with: "\n")
        let adjusted = NSRange(location: prefix.utf16.count, length: match.utf16.count)
        return FolderSearchRequest(hit: FolderSearchHit(text: match, before: request.hit.before,
                                                        after: request.hit.after, range: adjusted))
    }

    init(contentsOf url: URL) throws {
        try Task.checkCancellation()
        let data = try Self.read(url)
        hasBOM = data.starts(with: Self.bom)
        let bytes = hasBOM ? data.dropFirst(Self.bom.count) : data
        guard let decoded = String(bytes: bytes, encoding: .utf8) else { throw Issue.unsupportedEncoding }
        let otherLines = decoded.replacingOccurrences(of: "\r\n", with: "")
        usesCRLF = decoded.contains("\r\n") && !otherLines.utf8.contains(10) && !otherLines.utf8.contains(13)
        text = decoded
        savedText = decoded
    }

    static func create(at url: URL, in root: URL) throws -> String {
        let target = url.standardizedFileURL
        let parent = target.deletingLastPathComponent()
        let rootPath = root.standardizedFileURL.path
        let prefix = rootPath.hasSuffix("/") ? rootPath : rootPath + "/"
        guard target.path.hasPrefix(prefix), !target.lastPathComponent.hasPrefix("."),
              ["md", "markdown"].contains(target.pathExtension.lowercased()),
              parent.resolvingSymlinksInPath().path == parent.path else { throw Issue.invalidLocation }
        try Data().write(to: target, options: .withoutOverwriting)
        return String(target.path.dropFirst(prefix.count))
    }

    mutating func save(to url: URL) throws {
        guard isDirty else { return }
        let previous = data(for: savedText)
        let next = data(for: text)
        guard next.count <= Self.byteLimit else { throw Issue.tooLarge }
        var coordinationError: NSError?
        var result: Result<Void, Error>?
        NSFileCoordinator().coordinate(writingItemAt: url, options: .forReplacing, error: &coordinationError) { destination in
            result = Result {
                guard try Self.read(destination) == previous else { throw Issue.changedOnDisk }
                guard FileManager.default.isWritableFile(atPath: destination.path) else {
                    throw CocoaError(.fileWriteNoPermission, userInfo: [NSURLErrorKey: destination])
                }
                try next.write(to: destination, options: .atomic)
            }
        }
        if let coordinationError { throw coordinationError }
        guard let result else { throw CocoaError(.fileWriteUnknown) }
        try result.get()
        savedText = text
    }

    private func data(for source: String) -> Data {
        var data = hasBOM ? Data(Self.bom) : Data()
        let text = usesCRLF ? source.replacingOccurrences(of: "\r\n", with: "\n")
                                    .replacingOccurrences(of: "\n", with: "\r\n") : source
        data.append(contentsOf: text.utf8)
        return data
    }

    private static func read(_ url: URL) throws -> Data {
        let path = url.standardizedFileURL
        guard path.resolvingSymlinksInPath().path == path.path,
              try path.resourceValues(forKeys: [.isRegularFileKey]).isRegularFile == true else {
            throw CocoaError(.fileReadUnknown, userInfo: [NSURLErrorKey: url])
        }
        let file = try FileHandle(forReadingFrom: path)
        defer { try? file.close() }
        let data = try file.read(upToCount: byteLimit + 1) ?? Data()
        guard data.count <= byteLimit else { throw Issue.tooLarge }
        return data
    }
}

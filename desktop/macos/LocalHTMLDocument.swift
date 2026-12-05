import Darwin
import Foundation
import UniformTypeIdentifiers

struct LocalHTMLDocument: Hashable, Sendable {
    static let scheme = "mdpress-local-html"
    private static let host = "document"

    let sourceURL: URL
    let directory: URL
    let entry: URL
    let pages: [URL]

    init?(page: URL) {
        let page = page.standardizedFileURL.resolvingSymlinksInPath()
        guard page.isFileURL, Self.isHTML(page.pathExtension) else { return nil }
        self.sourceURL = page
        self.directory = page.deletingLastPathComponent()
        self.entry = Self.request(for: page.lastPathComponent)
        self.pages = []
        guard canOpen(entry) else { return nil }
    }

    init?(siteDirectory: URL) {
        let directory = siteDirectory.standardizedFileURL.resolvingSymlinksInPath()
        guard directory.isFileURL,
              let children = try? FileManager.default.contentsOfDirectory(at: directory,
                  includingPropertiesForKeys: [.isRegularFileKey, .isSymbolicLinkKey], options: .skipsHiddenFiles) else { return nil }
        let files = children.filter { file in
            guard let values = try? file.resourceValues(forKeys: [.isRegularFileKey, .isSymbolicLinkKey]) else { return false }
            return values.isRegularFile == true && values.isSymbolicLink != true
        }
        let html = files.filter { Self.isHTML($0.pathExtension) }.sorted {
            let order = $0.lastPathComponent.localizedStandardCompare($1.lastPathComponent)
            return order == .orderedSame ? $0.lastPathComponent < $1.lastPathComponent : order == .orderedAscending
        }
        let index = ["index.html", "index.htm"].lazy.compactMap { name in
            html.first { $0.lastPathComponent.lowercased() == name }
        }.first
        let hasMarkdown = files.contains {
            ["md", "markdown"].contains($0.pathExtension.lowercased()) && !$0.lastPathComponent.lowercased().hasSuffix(".html.md")
        }
        guard let first = index ?? (hasMarkdown ? nil : html.first) else { return nil }
        self.sourceURL = directory
        self.directory = directory
        self.entry = Self.request(for: first.lastPathComponent)
        self.pages = html.map { Self.request(for: $0.lastPathComponent) }
        guard canOpen(entry) else { return nil }
    }

    func canOpen(_ request: URL) -> Bool {
        guard let resource = openResource(for: request) else { return false }
        defer { try? resource.file.close() }
        return Self.isHTML((resource.path as NSString).pathExtension)
    }

    func sourceFile(for request: URL) -> URL? {
        guard let resource = openResource(for: request) else { return nil }
        defer { try? resource.file.close() }
        return directory.appendingPathComponent(resource.path)
    }

    func read(_ request: URL) throws -> (data: Data, mime: String) {
        guard let (path, file) = openResource(for: request) else {
            throw CocoaError(.fileReadNoSuchFile)
        }
        defer { try? file.close() }
        let limit = 64 * 1024 * 1024
        let data = try file.read(upToCount: limit + 1) ?? Data()
        guard data.count <= limit else { throw CocoaError(.fileReadTooLarge) }
        let type = UTType(filenameExtension: (path as NSString).pathExtension)?.preferredMIMEType
        return (data, type ?? "application/octet-stream")
    }

    private func openResource(for request: URL) -> (path: String, file: FileHandle)? {
        guard let path = relativePath(for: request) else { return nil }
        if let file = openFile(at: path) { return (path, file) }
        guard let encodedPath = URLComponents(url: request, resolvingAgainstBaseURL: false)?.percentEncodedPath,
              encodedPath.hasSuffix("/") else { return nil }
        let alternative = (path as NSString).deletingPathExtension + ".htm"
        if let file = openFile(at: alternative) { return (alternative, file) }
        return nil
    }

    private static func request(for path: String) -> URL {
        var components = URLComponents()
        components.scheme = scheme
        components.host = host
        components.path = "/" + path
        return components.url!
    }

    private static func isHTML(_ fileExtension: String) -> Bool {
        ["html", "htm"].contains(fileExtension.lowercased())
    }

    private func relativePath(for request: URL) -> String? {
        guard let components = URLComponents(url: request, resolvingAgainstBaseURL: false),
              components.scheme == Self.scheme, components.host == Self.host,
              components.user == nil, components.password == nil, components.port == nil,
              components.percentEncodedPath.hasPrefix("/") else { return nil }
        let path = components.percentEncodedPath.dropFirst()
        var segments = path.split(separator: "/", omittingEmptySubsequences: false)
        if segments.last == "" { segments.removeLast(); segments.append("index.html") }
        let decoded = segments.compactMap { $0.removingPercentEncoding }
        guard !decoded.isEmpty, decoded.count == segments.count,
              decoded.allSatisfy({ !$0.isEmpty && $0 != "." && $0 != ".." && !$0.contains("/") && !$0.contains("\\") && !$0.contains("\0") })
        else { return nil }
        return decoded.joined(separator: "/")
    }

    private func openFile(at relativePath: String) -> FileHandle? {
        let root = open(directory.path, O_RDONLY | O_DIRECTORY | O_NOFOLLOW | O_CLOEXEC)
        guard root >= 0 else { return nil }
        defer { close(root) }
        return FolderProjectIndex.openTextFile(relativePath, in: root)
    }
}

struct LocalHTMLPosition: Codable, Equatable {
    let page: URL
    let fraction: Double
}

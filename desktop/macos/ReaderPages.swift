import CryptoKit
import Foundation
import UniformTypeIdentifiers
import WebKit

/// Serves a built book to its reader under an address of its own. WebKit does
/// not let a page opened from disk read its neighbors, so every chapter used
/// to load as a new document. Here the page can fetch the next chapter and
/// swap only the text, as the published site does.
@MainActor
final class ReaderPages: NSObject, WKURLSchemeHandler {
    nonisolated static let scheme = "mdpress-book"

    /// The folder with the pages. A rebuilt book can take its place.
    private(set) var directory: URL
    // Names the book, so that a window showing two books can tell them apart.
    private let host: String
    private var tasks: [ObjectIdentifier: Task<Void, Never>] = [:]
    /// Whether WebKit has had anything from this book.
    private(set) var hasAnswered = false

    init(_ directory: URL) {
        let directory = directory.resolvingSymlinksInPath()
        self.directory = directory
        host = SHA256.hash(data: Data(directory.path.utf8)).prefix(8).map { String(format: "%02x", $0) }.joined()
    }

    func replaceDirectory(with directory: URL) {
        self.directory = directory.resolvingSymlinksInPath()
    }

    /// Whether a page of one build can go on under another build: everything
    /// it has loaded besides its text, such as styles, fonts and pictures, is
    /// still the same. The page would not load a changed file again.
    nonisolated static func sharesFiles(_ old: URL, _ new: URL) -> Bool {
        let keys: Set<URLResourceKey> = [.isRegularFileKey, .fileSizeKey, .contentModificationDateKey]
        let root = old.resolvingSymlinksInPath().path
        guard let files = FileManager.default.enumerator(at: old.resolvingSymlinksInPath(), includingPropertiesForKeys: Array(keys))
        else { return false }
        for case let file as URL in files where !["html", "json"].contains(file.pathExtension.lowercased()) {
            guard let before = try? file.resourceValues(forKeys: keys) else { return false }
            guard before.isRegularFile == true else { continue }
            let other = new.resolvingSymlinksInPath().appendingPathComponent(String(file.path.dropFirst(root.count + 1)))
            guard let after = try? other.resourceValues(forKeys: keys), after.isRegularFile == true else { continue }
            guard before.fileSize == after.fileSize else { return false }
            if before.contentModificationDate == after.contentModificationDate { continue }
            guard FileManager.default.contentsEqual(atPath: file.path, andPath: other.path) else { return false }
        }
        return true
    }

    var cover: URL { directory.appendingPathComponent("index.html") }

    /// The page with this reading position, also when its file has a new name.
    func chapter(at position: ReadingPosition?) -> URL? {
        guard let position else { return nil }
        return chapter(named: position.chapter) ?? renamedChapter(titled: position.chapterTitle)
    }

    func chapter(named path: String) -> URL? {
        guard !path.contains("\\"), path.split(separator: "/", omittingEmptySubsequences: false)
            .allSatisfy({ !$0.isEmpty && $0 != "." && $0 != ".." }) else { return nil }
        let url = directory.appendingPathComponent(path)
        guard url.pathExtension.lowercased() == "html", contains(url),
              (try? url.resourceValues(forKeys: [.isRegularFileKey]).isRegularFile) == true else { return nil }
        return url
    }

    private struct ChapterEntry: Decodable {
        let t: String
        let f: String?
    }

    private func renamedChapter(titled title: String?) -> URL? {
        let index = directory.appendingPathComponent("search-index.json")
        guard let title, !title.isEmpty, contains(index),
              let data = try? Data(contentsOf: index),
              let entries = try? JSONDecoder().decode([ChapterEntry].self, from: data) else { return nil }
        let paths = entries.filter { $0.t == title }.compactMap(\.f)
        guard paths.count == 1 else { return nil }
        return chapter(named: paths[0])
    }

    func contains(_ url: URL) -> Bool {
        url.isFileURL && url.resolvingSymlinksInPath().path.hasPrefix(directory.path + "/")
    }

    func address(of file: URL) -> URL? {
        let path = file.resolvingSymlinksInPath().path
        guard path.hasPrefix(directory.path + "/") else { return nil }
        var address = URLComponents()
        address.scheme = Self.scheme
        address.host = host
        address.path = String(path.dropFirst(directory.path.count))
        return address.url
    }

    /// The file behind an address, or nil when the address is not in the book.
    func file(at address: URL) -> URL? {
        guard let parts = URLComponents(url: address, resolvingAgainstBaseURL: false),
              parts.scheme == Self.scheme, parts.host == host, parts.user == nil, parts.password == nil, parts.port == nil,
              let path = parts.percentEncodedPath.removingPercentEncoding, path.hasPrefix("/"), !path.contains("\0")
        else { return nil }
        let file = directory.appendingPathComponent(String(path.dropFirst())).resolvingSymlinksInPath()
        return file.path.hasPrefix(directory.path + "/") ? file : nil
    }

    func webView(_ webView: WKWebView, start task: any WKURLSchemeTask) {
        guard let address = task.request.url, let file = file(at: address) else {
            task.didFailWithError(URLError(.fileDoesNotExist))
            return
        }
        let range = task.request.value(forHTTPHeaderField: "Range")
        let id = ObjectIdentifier(task)
        let worker = Task.detached(priority: .userInitiated) { try Self.read(file, range: range) }
        tasks[id] = Task { [weak self] in
            let result = await worker.result
            // WebKit raises an exception when a stopped task gets an answer.
            guard !Task.isCancelled, self?.tasks.removeValue(forKey: id) != nil else { return }
            guard case .success(let answer) = result,
                  let response = HTTPURLResponse(url: address, statusCode: answer.status, httpVersion: "HTTP/1.1",
                                                 headerFields: answer.headers) else {
                task.didFailWithError(URLError(.fileDoesNotExist))
                return
            }
            task.didReceive(response)
            task.didReceive(answer.data)
            task.didFinish()
            self?.hasAnswered = true
        }
    }

    func webView(_ webView: WKWebView, stop task: any WKURLSchemeTask) {
        tasks.removeValue(forKey: ObjectIdentifier(task))?.cancel()
    }

    struct Answer: Sendable {
        let status: Int
        let headers: [String: String]
        let data: Data
    }

    /// Reads a file, or the part of it a player asks for.
    nonisolated static func read(_ file: URL, range: String? = nil) throws -> Answer {
        guard try file.resourceValues(forKeys: [.isRegularFileKey]).isRegularFile == true else {
            throw CocoaError(.fileReadNoSuchFile)
        }
        var type = UTType(filenameExtension: file.pathExtension)?.preferredMIMEType ?? "application/octet-stream"
        if type.hasPrefix("text/") || type == "application/json" { type += "; charset=utf-8" }
        var headers = ["Content-Type": type, "Accept-Ranges": "bytes", "Cache-Control": "no-cache"]
        let handle = try FileHandle(forReadingFrom: file)
        defer { try? handle.close() }
        guard let range else {
            let data = try handle.readToEnd() ?? Data()
            headers["Content-Length"] = String(data.count)
            return Answer(status: 200, headers: headers, data: data)
        }
        let size = try handle.seekToEnd()
        guard let bytes = byteRange(range, of: size) else {
            headers["Content-Range"] = "bytes */\(size)"
            return Answer(status: 416, headers: headers, data: Data())
        }
        try handle.seek(toOffset: bytes.lowerBound)
        let data = try handle.read(upToCount: Int(bytes.count)) ?? Data()
        headers["Content-Length"] = String(data.count)
        headers["Content-Range"] = "bytes \(bytes.lowerBound)-\(bytes.lowerBound + UInt64(max(data.count, 1)) - 1)/\(size)"
        return Answer(status: 206, headers: headers, data: data)
    }

    nonisolated static func byteRange(_ header: String, of size: UInt64) -> Range<UInt64>? {
        guard size > 0, header.hasPrefix("bytes=") else { return nil }
        let ends = header.dropFirst(6).split(separator: "-", omittingEmptySubsequences: false)
        guard ends.count == 2 else { return nil }
        if ends[0].isEmpty {
            guard let last = UInt64(ends[1]), last > 0 else { return nil }
            return size - min(last, size)..<size
        }
        guard let first = UInt64(ends[0]), first < size else { return nil }
        if ends[1].isEmpty { return first..<size }
        guard let last = UInt64(ends[1]), last >= first else { return nil }
        return first..<min(last, size - 1) + 1
    }
}

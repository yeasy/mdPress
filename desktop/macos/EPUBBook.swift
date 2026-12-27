import Foundation
import WebKit

final class EPUBBook {
    struct Chapter: Decodable {
        let path: String
        let title: String
        let linear: Bool
        let fixedLayout: Bool?
    }

    struct ContentsEntry: Decodable {
        let title: String
        let path: String?
        let fragment: String?
        let depth: Int
    }

    private struct Package: Decodable {
        let identity: String
        let title: String
        let author: String
        let direction: String
        let chapters: [Chapter]
        let contents: [ContentsEntry]
        let resources: [String: String]
    }

    enum OpenError: LocalizedError {
        case encrypted
        case invalid(String)
        case protectionUnavailable

        var errorDescription: String? {
            switch self {
            case .encrypted:
                words("This EPUB is encrypted. Open it in the reader authorized for that book.",
                      "这本 EPUB 已加密。请用获得此书授权的阅读器打开。")
            case .invalid:
                words("This EPUB could not be read. Check that the file is a complete, supported EPUB book.",
                      "无法读取这本 EPUB。请确认文件完整且格式受支持。")
            case .protectionUnavailable:
                words("The local-only reader could not start. Try closing and reopening mdPress.",
                      "无法启动离线阅读器。请重新打开 mdPress 后再试。")
            }
        }
    }

    static let scheme = "mdpress-epub"
    private static let host = "book"
    let source: URL
    let title: String
    let author: String
    let identity: String
    let chapters: [Chapter]
    let contents: [ContentsEntry]
    let rightToLeft: Bool
    let networkRules: WKContentRuleList
    private let directory: URL
    private let resources: [String: String]

    var hasNavigableContents: Bool {
        let links = contents.filter { $0.path != nil }
        return links.count > 1 || links.first?.fragment != nil
    }

    private init(source: URL, directory: URL, package: Package, networkRules: WKContentRuleList) {
        self.source = source
        self.directory = directory
        self.networkRules = networkRules
        title = package.title.isEmpty ? source.deletingPathExtension().lastPathComponent : package.title
        author = package.author
        identity = package.identity
        chapters = package.chapters
        contents = package.contents
        rightToLeft = package.direction == "rtl"
        resources = package.resources
    }

    deinit { try? FileManager.default.removeItem(at: directory) }

    @MainActor
    static func open(_ source: URL, executable: URL) async throws -> EPUBBook {
        let files = FileManager.default
        let directory = try DesktopExport.scratchFolder()
        do {
            let content = directory.appendingPathComponent("content", isDirectory: true)
            try files.createDirectory(at: content, withIntermediateDirectories: false,
                                      attributes: [.posixPermissions: 0o700])
            let bytes = try await DesktopExport(executable: executable).prepareEPUB(source, in: directory, extractingTo: content)
            let package = try JSONDecoder().decode(Package.self, from: bytes)
            guard !package.chapters.isEmpty else { throw OpenError.invalid("") }
            let rules = try await localResourcePolicy()
            try Task.checkCancellation()
            return EPUBBook(source: source, directory: directory, package: package, networkRules: rules)
        } catch {
            try? files.removeItem(at: directory)
            switch error {
            case let DesktopError.commandFailed(log):
                if log.contains("EPUB encryption is not supported") { throw OpenError.encrypted }
                throw OpenError.invalid(log)
            case is DecodingError:
                throw OpenError.invalid("")
            default:
                throw error
            }
        }
    }

    @MainActor
    private static func localResourcePolicy() async throws -> WKContentRuleList {
        let encoded = #"""
        [{"trigger":{"url-filter":".*"},"action":{"type":"block"}},
         {"trigger":{"url-filter":"^mdpress-epub:"},"action":{"type":"ignore-previous-rules"}},
         {"trigger":{"url-filter":"^data:"},"action":{"type":"ignore-previous-rules"}},
         {"trigger":{"url-filter":"^about:"},"action":{"type":"ignore-previous-rules"}}]
        """#
        do {
            guard let list = try await WKContentRuleListStore.default()
                .compileContentRuleList(forIdentifier: "mdpress-epub-local-v1", encodedContentRuleList: encoded) else {
                throw OpenError.protectionUnavailable
            }
            return list
        } catch {
            throw OpenError.protectionUnavailable
        }
    }

    func chapterIndex(at path: String) -> Int? {
        chapters.firstIndex { $0.path == path }
    }

    func url(for path: String) -> URL? {
        guard resources[path] != nil else { return nil }
        var url = URLComponents()
        url.scheme = Self.scheme
        url.host = Self.host
        url.path = "/" + path
        return url.url
    }

    func localPath(for url: URL) -> String? {
        guard let parts = URLComponents(url: url, resolvingAgainstBaseURL: false),
              parts.scheme == Self.scheme, parts.host == Self.host, parts.port == nil,
              parts.user == nil, parts.password == nil, parts.path.hasPrefix("/"),
              !parts.percentEncodedPath.lowercased().contains("%2f") else { return nil }
        let path = String(parts.path.dropFirst())
        return resources[path] == nil ? nil : path
    }

    func resource(for url: URL) -> (file: URL, mime: String)? {
        guard let path = localPath(for: url), let mime = resources[path] else { return nil }
        return (directory.appendingPathComponent("content", isDirectory: true).appendingPathComponent(path), mime)
    }
}

struct EPUBPosition: Codable, Equatable {
    let path: String
    let fraction: Double

    static func load(for identity: String, defaults: UserDefaults = .standard) -> EPUBPosition? {
        guard let data = defaults.data(forKey: key(for: identity)),
              let position = try? PropertyListDecoder().decode(Self.self, from: data),
              (0...1).contains(position.fraction) else { return nil }
        return position
    }

    func store(for identity: String, defaults: UserDefaults = .standard) {
        guard (0...1).contains(fraction), let data = try? PropertyListEncoder().encode(self) else { return }
        defaults.set(data, forKey: Self.key(for: identity))
    }

    private static func key(for identity: String) -> String { "epubReadingPosition." + identity }
}

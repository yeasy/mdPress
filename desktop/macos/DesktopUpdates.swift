import Combine
import Foundation

struct DesktopUpdateVersion: Comparable, CustomStringConvertible {
    private let major: Int
    private let minor: Int
    private let patch: Int

    init?(_ version: String) {
        let parts = version.split(separator: ".", omittingEmptySubsequences: false)
        guard parts.count == 3, parts.allSatisfy({ part in
            part.utf8.allSatisfy { (48...57).contains($0) }
        }), let major = Int(parts[0]), let minor = Int(parts[1]), let patch = Int(parts[2]) else { return nil }
        self.major = major
        self.minor = minor
        self.patch = patch
    }

    var description: String { "\(major).\(minor).\(patch)" }

    static func < (lhs: Self, rhs: Self) -> Bool {
        (lhs.major, lhs.minor, lhs.patch) < (rhs.major, rhs.minor, rhs.patch)
    }
}

enum HomebrewDesktopUpdate {
    static let command = "brew update && brew upgrade --formula yeasy/tap/mdpress"
    private static let formulaURL = URL(string: "https://raw.githubusercontent.com/yeasy/homebrew-tap/HEAD/Formula/mdpress.rb")!

    private struct Receipt: Decodable {
        struct Source: Decodable {
            let tap: String
            let spec: String
        }
        let source: Source
    }

    static func manages(_ bundleURL: URL) -> Bool {
        let keg = bundleURL.resolvingSymlinksInPath().deletingLastPathComponent()
        let formula = keg.deletingLastPathComponent()
        guard formula.lastPathComponent == "mdpress",
              formula.deletingLastPathComponent().lastPathComponent == "Cellar",
              let data = try? Data(contentsOf: keg.appendingPathComponent("INSTALL_RECEIPT.json")),
              let receipt = try? JSONDecoder().decode(Receipt.self, from: data) else { return false }
        return receipt.source.tap == "yeasy/tap" && receipt.source.spec == "stable"
    }

    static func check(session: URLSession = .shared) async throws -> DesktopUpdateVersion {
        let request = URLRequest(url: formulaURL, cachePolicy: .reloadIgnoringLocalCacheData, timeoutInterval: 10)
        let (data, response) = try await session.data(for: request)
        guard (response as? HTTPURLResponse)?.statusCode == 200 else { throw URLError(.badServerResponse) }
        return try parseFormula(data)
    }

    static func parseFormula(_ data: Data) throws -> DesktopUpdateVersion {
        // Match the source archive written by the release workflow, including both version fields.
        let prefix = #"url "https://github.com/yeasy/mdPress/releases/download/v"#
        for line in String(decoding: data, as: UTF8.self).split(whereSeparator: \.isNewline) {
            let declaration = line.trimmingCharacters(in: .whitespaces)
            guard declaration.hasPrefix(prefix) else { continue }
            let archive = declaration.dropFirst(prefix.count)
            let version = archive.prefix(while: { $0 != "/" })
            guard archive == "\(version)/mdpress-\(version).tar.gz\"",
                  let parsed = DesktopUpdateVersion(String(version)) else { break }
            return parsed
        }
        throw URLError(.cannotParseResponse)
    }
}

@MainActor
final class DesktopUpdateCommandCopy: ObservableObject {
    enum Feedback: Equatable { case copied, failed }

    @Published private(set) var feedback: Feedback?
    private var dismissal: Task<Void, Never>?

    deinit { dismissal?.cancel() }

    func copy(using write: (String) -> Bool) {
        dismissal?.cancel()
        feedback = write(HomebrewDesktopUpdate.command) ? .copied : .failed
        dismissal = Task { [weak self] in
            do { try await Task.sleep(for: .seconds(2)) } catch { return }
            guard !Task.isCancelled else { return }
            self?.feedback = nil
        }
    }
}

@MainActor
final class DesktopUpdates: ObservableObject {
    enum Notice: Equatable {
        case checking, current, available(DesktopUpdateVersion), unavailable
    }

    private static let preference = "automaticallyCheckDesktopUpdates"
    private static let lastCheck = "lastDesktopUpdateCheck"
    private static let dismissedVersion = "dismissedDesktopUpdateVersion"
    private static let checkInterval: TimeInterval = 24 * 60 * 60

    let installedVersion: DesktopUpdateVersion?
    @Published private(set) var notice: Notice?
    @Published var automaticallyChecks: Bool {
        didSet {
            defaults.set(automaticallyChecks, forKey: Self.preference)
            if automaticallyChecks {
                checkAutomatically()
            } else if notice != .checking {
                request?.cancel()
                request = nil
            }
        }
    }

    private let defaults: UserDefaults
    private let now: () -> Date
    private let fetchVersion: () async throws -> DesktopUpdateVersion
    private var request: Task<Void, Never>?

    convenience init(bundle: Bundle) {
        let version = bundle.object(forInfoDictionaryKey: "CFBundleShortVersionString") as? String
        self.init(installedVersion: HomebrewDesktopUpdate.manages(bundle.bundleURL)
                  ? version.flatMap(DesktopUpdateVersion.init) : nil)
    }

    init(installedVersion: DesktopUpdateVersion?, defaults: UserDefaults = .standard,
         now: @escaping () -> Date = Date.init,
         fetchVersion: @escaping () async throws -> DesktopUpdateVersion = { try await HomebrewDesktopUpdate.check() }) {
        self.installedVersion = installedVersion
        self.defaults = defaults
        self.now = now
        self.fetchVersion = fetchVersion
        automaticallyChecks = defaults.object(forKey: Self.preference) as? Bool ?? true
    }

    func checkManually() {
        guard let installedVersion else { return }
        notice = .checking
        startCheck(installedVersion: installedVersion, at: now())
    }

    func checkAutomatically() {
        guard automaticallyChecks, let installedVersion, request == nil else { return }
        let date = now()
        if let last = defaults.object(forKey: Self.lastCheck) as? Date {
            let elapsed = date.timeIntervalSince(last)
            guard elapsed < 0 || elapsed >= Self.checkInterval else { return }
        }
        startCheck(installedVersion: installedVersion, at: date)
    }

    func dismissNotice() {
        guard notice != .checking else { return }
        if case let .available(version) = notice {
            defaults.set(version.description, forKey: Self.dismissedVersion)
        }
        notice = nil
    }

    private func startCheck(installedVersion: DesktopUpdateVersion, at date: Date) {
        // A manual check can show the result of an automatic request already in progress.
        guard request == nil else { return }
        defaults.set(date, forKey: Self.lastCheck)
        request = Task { [weak self, fetchVersion] in
            let version = try? await fetchVersion()
            guard !Task.isCancelled, let self else { return }
            request = nil
            let manual = notice == .checking
            if let version, version > installedVersion {
                if manual || defaults.string(forKey: Self.dismissedVersion) != version.description {
                    notice = .available(version)
                }
            } else if manual {
                notice = version == nil ? .unavailable : .current
            } else if version != nil, case .available = notice {
                notice = nil
            }
        }
    }
}

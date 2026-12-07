import Combine
import Foundation
import OSLog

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

/// An update installed in place of the running app, ready to reopen.
struct InstalledDesktopUpdate: Equatable {
    let version: DesktopUpdateVersion
    let bundleURL: URL

    /// Whether the app at `bundleURL` is mdPress `version`, read from disk:
    /// Bundle can cache the Info.plist of an app replaced at the same path.
    static func isApp(at bundleURL: URL, identifier: String, version: DesktopUpdateVersion) -> Bool {
        let contents = bundleURL.resolvingSymlinksInPath().appendingPathComponent("Contents", isDirectory: true)
        guard let data = try? Data(contentsOf: contents.appendingPathComponent("Info.plist")),
              let info = (try? PropertyListSerialization.propertyList(from: data, format: nil)) as? [String: Any],
              info["CFBundleIdentifier"] as? String == identifier,
              let value = info["CFBundleShortVersionString"] as? String, DesktopUpdateVersion(value) == version,
              let executableName = info["CFBundleExecutable"] as? String, !executableName.isEmpty,
              !executableName.contains("/"), executableName != ".", executableName != ".." else { return false }
        let executables = contents.appendingPathComponent("MacOS", isDirectory: true)
        let executable = executables.appendingPathComponent(executableName).resolvingSymlinksInPath()
        return executable.deletingLastPathComponent().path == executables.path
            && FileManager.default.isExecutableFile(atPath: executable.path)
    }
}

enum HomebrewDesktopUpdate {
    /// The newest stable desktop release, as the tap's Cask publishes it.
    struct Release: Equatable {
        let version: DesktopUpdateVersion
        /// SHA-256 of the release ZIP, lowercase hex.
        let sha256: String
    }

    static let command = "brew update && brew upgrade --cask yeasy/tap/mdpress-desktop"
    private static let caskURL = URL(string: "https://raw.githubusercontent.com/yeasy/homebrew-tap/HEAD/Casks/mdpress-desktop.rb")!

    static func check(session: URLSession = .shared) async throws -> DesktopUpdateVersion {
        try parseCask(await cask(session: session))
    }

    static func latestRelease(session: URLSession = .shared) async throws -> Release {
        try parseRelease(await cask(session: session))
    }

    private static func cask(session: URLSession) async throws -> Data {
        let request = URLRequest(url: caskURL, cachePolicy: .reloadIgnoringLocalCacheData, timeoutInterval: 10)
        let (data, response) = try await session.data(for: request)
        guard (response as? HTTPURLResponse)?.statusCode == 200 else { throw URLError(.badServerResponse) }
        return data
    }

    static func parseRelease(_ data: Data) throws -> Release {
        let version = try parseCask(data)
        let prefix = #"sha256 ""#
        for line in String(decoding: data, as: UTF8.self).split(whereSeparator: \.isNewline) {
            let declaration = line.trimmingCharacters(in: .whitespaces)
            guard declaration.hasPrefix(prefix) else { continue }
            let digest = String(declaration.dropFirst(prefix.count).dropLast())
            guard declaration.last == "\"", isSHA256(digest) else { break }
            return Release(version: version, sha256: digest)
        }
        throw URLError(.cannotParseResponse)
    }

    static func isSHA256(_ value: String) -> Bool {
        value.utf8.count == 64 && value.utf8.allSatisfy { (48...57).contains($0) || (97...102).contains($0) }
    }

    static func parseCask(_ data: Data) throws -> DesktopUpdateVersion {
        let prefix = #"version ""#
        for line in String(decoding: data, as: UTF8.self).split(whereSeparator: \.isNewline) {
            let declaration = line.trimmingCharacters(in: .whitespaces)
            guard declaration.hasPrefix(prefix) else { continue }
            guard declaration.last == "\"",
                  let parsed = DesktopUpdateVersion(String(declaration.dropFirst(prefix.count).dropLast())) else { break }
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
        case installing, installFailed(DesktopUpdateVersion)
        case ready(InstalledDesktopUpdate), restartFailed(InstalledDesktopUpdate)

        var holdsInstallation: Bool { self == .installing || installedUpdate != nil }

        var installedUpdate: InstalledDesktopUpdate? {
            switch self {
            case let .ready(update), let .restartFailed(update): update
            default: nil
            }
        }
    }

    private static let preference = "automaticallyCheckDesktopUpdates"
    private static let lastCheck = "lastDesktopUpdateCheck"
    private static let dismissedVersion = "dismissedDesktopUpdateVersion"
    private static let checkInterval: TimeInterval = 24 * 60 * 60
    private static let logger = Logger(subsystem: "io.github.yeasy.mdpress.desktop", category: "Updates")

    static let releasesURL = URL(string: "https://github.com/yeasy/mdpress/releases/latest")!

    let installedVersion: DesktopUpdateVersion?
    /// False for a copy installed from the release ZIP: it learns of updates
    /// the same way, but installs the new release ZIP itself.
    let installsWithHomebrew: Bool
    var canInstallUpdates: Bool { installUpdate != nil }
    @Published private(set) var notice: Notice?
    @Published private(set) var isRestarting = false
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
    private let installUpdate: ((DesktopUpdateVersion) async throws -> InstalledDesktopUpdate)?
    private var request: Task<Void, Never>?

    convenience init(bundle: Bundle) {
        guard let installation = HomebrewDesktopInstallation(bundle: bundle) else {
            // A copy from the release ZIP checks for updates too, and replaces
            // itself when it can write where it is installed. A build whose
            // version is not a release (x.y.z) is a development copy and does not.
            let release = ReleaseDesktopInstallation(bundle: bundle)
            self.init(installedVersion: Self.releaseVersion(of: bundle), installsWithHomebrew: false,
                      installUpdate: release.map { release in { minimum in try await release.upgrade(toAtLeast: minimum) } })
            return
        }
        self.init(installedVersion: installation.installedVersion, installUpdate: installation.canUpgrade
            ? { minimum in try await installation.upgrade(toAtLeast: minimum) } : nil)
    }

    nonisolated static func releaseVersion(of bundle: Bundle) -> DesktopUpdateVersion? {
        guard bundle.bundleURL.pathExtension == "app",
              let value = bundle.object(forInfoDictionaryKey: "CFBundleShortVersionString") as? String else { return nil }
        return DesktopUpdateVersion(value)
    }

    init(installedVersion: DesktopUpdateVersion?, installsWithHomebrew: Bool = true, defaults: UserDefaults = .standard,
         now: @escaping () -> Date = Date.init,
         installUpdate: ((DesktopUpdateVersion) async throws -> InstalledDesktopUpdate)? = nil,
         fetchVersion: @escaping () async throws -> DesktopUpdateVersion = { try await HomebrewDesktopUpdate.check() }) {
        self.installedVersion = installedVersion
        self.installsWithHomebrew = installsWithHomebrew
        self.defaults = defaults
        self.now = now
        self.installUpdate = installUpdate
        self.fetchVersion = fetchVersion
        automaticallyChecks = defaults.object(forKey: Self.preference) as? Bool ?? true
    }

    func checkManually() {
        guard let installedVersion, notice?.holdsInstallation != true else { return }
        notice = .checking
        startCheck(installedVersion: installedVersion, at: now())
    }

    func checkAutomatically() {
        guard automaticallyChecks, let installedVersion, request == nil, notice?.holdsInstallation != true else { return }
        let date = now()
        if let last = defaults.object(forKey: Self.lastCheck) as? Date {
            let elapsed = date.timeIntervalSince(last)
            guard elapsed < 0 || elapsed >= Self.checkInterval else { return }
        }
        startCheck(installedVersion: installedVersion, at: date)
    }

    func dismissNotice() {
        guard notice != .checking, notice?.holdsInstallation != true else { return }
        switch notice {
        case let .available(version), let .installFailed(version):
            defaults.set(version.description, forKey: Self.dismissedVersion)
        default: break
        }
        notice = nil
    }

    func installAndRestart(_ quit: @escaping () -> Void) {
        guard let installUpdate else { return }
        let version: DesktopUpdateVersion
        switch notice {
        case let .available(available), let .installFailed(available): version = available
        default: return
        }
        request?.cancel()
        request = nil
        notice = .installing
        Task { [weak self] in
            do {
                let update = try await installUpdate(version)
                self?.notice = .ready(update)
                self?.restart(quit)
            } catch {
                Self.logger.error("Desktop update failed: \(error.localizedDescription, privacy: .private)")
                self?.notice = .installFailed(version)
            }
        }
    }

    func restart(_ quit: () -> Void) {
        guard notice?.installedUpdate != nil, !isRestarting else { return }
        isRestarting = true
        quit()
    }

    func cancelRestart() { isRestarting = false }

    func scheduleRelaunchIfRequested(didSchedule: @MainActor (DesktopUpdateVersion) -> Void = { _ in },
                                     using schedule: @MainActor (URL) throws -> Void = DesktopUpdateRelaunch.schedule(for:)) -> Bool {
        guard isRestarting, let update = notice?.installedUpdate else { return true }
        isRestarting = false
        do {
            try schedule(update.bundleURL)
            didSchedule(update.version)
            return true
        } catch {
            Self.logger.error("Could not schedule mdPress restart: \(error.localizedDescription, privacy: .private)")
            notice = .restartFailed(update)
            return false
        }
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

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
        /// SHA-256 of the release ZIP, lowercase hex. Nil when the Cask gives
        /// none usable: the release is still announced, but not installed from the ZIP.
        let sha256: String?
        /// What the name of that ZIP ends with: "-arm64" or "-x86_64" for the
        /// app built for this Mac's chip, or nothing for the universal one.
        var variant = ""
    }

    static let command = "brew update && brew upgrade --cask yeasy/tap/mdpress-desktop"
    private static let caskURL = URL(string: "https://raw.githubusercontent.com/yeasy/homebrew-tap/HEAD/Casks/mdpress-desktop.rb")!

    /// Read once per check: installing uses the release this check announced,
    /// not a second read that a stale CDN copy of the Cask could contradict.
    static func check(session: URLSession = .shared) async throws -> Release {
        let request = URLRequest(url: caskURL, cachePolicy: .reloadIgnoringLocalCacheData, timeoutInterval: 10)
        let (data, response) = try await session.data(for: request)
        guard (response as? HTTPURLResponse)?.statusCode == 200 else { throw URLError(.badServerResponse) }
        return try parseRelease(data)
    }

    /// The Cask gives the universal ZIP's checksum, then overrides it in an
    /// on_arm and an on_intel block with those of the ZIPs for one chip.
    static func parseRelease(_ data: Data, appleSilicon: Bool = isAppleSilicon) throws -> Release {
        let version = try parseCask(data)
        var checksums: [String: String] = [:]
        var block = ""
        for line in String(decoding: data, as: UTF8.self).split(whereSeparator: \.isNewline) {
            let declaration = line.trimmingCharacters(in: .whitespaces)
            switch declaration {
            case "on_arm do": block = "-arm64"
            case "on_intel do": block = "-x86_64"
            case "end": block = ""
            default:
                let prefix = #"sha256 ""#
                guard declaration.hasPrefix(prefix), checksums[block] == nil else { continue }
                let digest = String(declaration.dropFirst(prefix.count).dropLast())
                checksums[block] = declaration.last == "\"" && isSHA256(digest) ? digest : ""
            }
        }
        let variant = appleSilicon ? "-arm64" : "-x86_64"
        if let digest = checksums[variant], !digest.isEmpty {
            return Release(version: version, sha256: digest, variant: variant)
        }
        return Release(version: version, sha256: checksums[""].flatMap { $0.isEmpty ? nil : $0 })
    }

    /// The Mac's chip, not the process's architecture: a copy for Intel that
    /// runs under Rosetta is replaced by the one that does not need it.
    static let isAppleSilicon: Bool = {
        var value: Int32 = 0
        var size = MemoryLayout<Int32>.size
        return sysctlbyname("hw.optional.arm64", &value, &size, nil, 0) == 0 && value == 1
    }()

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
    private let fetchRelease: () async throws -> HomebrewDesktopUpdate.Release
    private let installUpdate: ((HomebrewDesktopUpdate.Release) async throws -> InstalledDesktopUpdate)?
    /// The release the notice names; installing installs exactly this one.
    private var announced: HomebrewDesktopUpdate.Release?
    private var request: Task<Void, Never>?
    /// How long “up to date” stays after a manual check: it confirms the
    /// check and needs no answer, so it leaves on its own.
    private let currentNoticeLifetime: Duration
    private var currentNoticeExpiry: Task<Void, Never>?

    convenience init(bundle: Bundle) {
        guard let installation = HomebrewDesktopInstallation(bundle: bundle) else {
            // A copy from the release ZIP checks for updates too, and replaces
            // itself when it can write where it is installed. A build whose
            // version is not a release (x.y.z) is a development copy and does not.
            let release = ReleaseDesktopInstallation(bundle: bundle)
            self.init(installedVersion: Self.releaseVersion(of: bundle), installsWithHomebrew: false,
                      installUpdate: release.map { installation in { try await installation.upgrade(to: $0) } })
            return
        }
        self.init(installedVersion: installation.installedVersion, installUpdate: installation.canUpgrade
            ? { try await installation.upgrade(toAtLeast: $0.version) } : nil)
    }

    nonisolated static func releaseVersion(of bundle: Bundle) -> DesktopUpdateVersion? {
        guard bundle.bundleURL.pathExtension == "app",
              let value = bundle.object(forInfoDictionaryKey: "CFBundleShortVersionString") as? String else { return nil }
        return DesktopUpdateVersion(value)
    }

    init(installedVersion: DesktopUpdateVersion?, installsWithHomebrew: Bool = true, defaults: UserDefaults = .standard,
         now: @escaping () -> Date = Date.init, currentNoticeLifetime: Duration = .seconds(4),
         installUpdate: ((HomebrewDesktopUpdate.Release) async throws -> InstalledDesktopUpdate)? = nil,
         fetchRelease: @escaping () async throws -> HomebrewDesktopUpdate.Release = { try await HomebrewDesktopUpdate.check() }) {
        self.installedVersion = installedVersion
        self.installsWithHomebrew = installsWithHomebrew
        self.defaults = defaults
        self.now = now
        self.installUpdate = installUpdate
        self.fetchRelease = fetchRelease
        self.currentNoticeLifetime = currentNoticeLifetime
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
        guard let installUpdate, let release = announced else { return }
        switch notice {
        case .available(release.version), .installFailed(release.version): break
        default: return
        }
        request?.cancel()
        request = nil
        notice = .installing
        Task { [weak self] in
            do {
                let update = try await installUpdate(release)
                self?.notice = .ready(update)
                self?.restart(quit)
            } catch {
                Self.logger.error("Desktop update failed: \(error.localizedDescription, privacy: .private)")
                self?.notice = .installFailed(release.version)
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

    private func expireCurrentNotice() {
        currentNoticeExpiry?.cancel()
        currentNoticeExpiry = Task { [weak self, currentNoticeLifetime] in
            do { try await Task.sleep(for: currentNoticeLifetime) } catch { return }
            guard let self, notice == .current else { return }
            notice = nil
        }
    }

    private func startCheck(installedVersion: DesktopUpdateVersion, at date: Date) {
        // A manual check can show the result of an automatic request already in progress.
        guard request == nil else { return }
        defaults.set(date, forKey: Self.lastCheck)
        request = Task { [weak self, fetchRelease] in
            let release = try? await fetchRelease()
            guard !Task.isCancelled, let self else { return }
            request = nil
            let manual = notice == .checking
            if let release, release.version > installedVersion {
                if manual || defaults.string(forKey: Self.dismissedVersion) != release.version.description {
                    announced = release
                    notice = .available(release.version)
                }
            } else if manual {
                notice = release == nil ? .unavailable : .current
                if release != nil { expireCurrentNotice() }
            } else if release != nil, case .available = notice {
                notice = nil
            }
        }
    }
}

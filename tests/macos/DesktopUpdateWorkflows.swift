import Combine
import Foundation

@main
struct DesktopUpdateWorkflows {
    @MainActor
    static func main() async throws {
        try await verifyDesktopUpdateRelaunch()
        try verifyVersions()
        verifyCopyFeedback()
        try await verifyChecks()
        try await verifyInstallationAndRestart()
        try await verifyHomebrewUpgrade()
        try verifyReleaseZIPCopy()
        try await verifyReleaseUpgrade()
    }

    // A copy installed from the release ZIP checks like a Homebrew copy and,
    // where it can write, installs the update itself.
    @MainActor
    private static func verifyReleaseZIPCopy() throws {
        let root = FileManager.default.temporaryDirectory.appendingPathComponent(UUID().uuidString, isDirectory: true)
        defer { try? FileManager.default.removeItem(at: root) }
        func bundle(named name: String, version: String) throws -> Bundle {
            let contents = root.appendingPathComponent(name).appendingPathComponent("Contents", isDirectory: true)
            try FileManager.default.createDirectory(at: contents, withIntermediateDirectories: true)
            let plist: [String: Any] = ["CFBundleIdentifier": "test.\(UUID().uuidString)", "CFBundleShortVersionString": version,
                                        "CFBundleExecutable": "MDPress"]
            try PropertyListSerialization.data(fromPropertyList: plist, format: .xml, options: 0)
                .write(to: contents.appendingPathComponent("Info.plist"))
            return Bundle(url: root.appendingPathComponent(name))!
        }
        let release = DesktopUpdates(bundle: try bundle(named: "mdPress.app", version: "0.17.14"))
        precondition(release.installedVersion?.description == "0.17.14" && !release.installsWithHomebrew && release.canInstallUpdates,
                     "A writable release ZIP copy should check for updates and install them itself")
        let development = DesktopUpdates(bundle: try bundle(named: "Dev.app", version: "0.17.14-dev"))
        precondition(development.installedVersion == nil,
                     "A development build should not check for updates")
    }

    private static func verifyVersions() throws {
        let installed = DesktopUpdateVersion("0.9.9")!
        let available = try HomebrewDesktopUpdate.parseCask(cask("0.10.0"))
        precondition(installed < available && available.description == "0.10.0")

        let digest = String(repeating: "0123456789abcdef", count: 4)
        let release = try HomebrewDesktopUpdate.parseRelease(cask("0.10.0", sha256: digest))
        precondition(release == HomebrewDesktopUpdate.Release(version: available, sha256: digest))
        // Each Mac gets the ZIP for its chip, by the checksum of that ZIP.
        let arm = String(repeating: "a", count: 64), intel = String(repeating: "b", count: 64)
        func chips(_ arm: String, _ intel: String) -> Data {
            Data("""
            cask "mdpress-desktop" do
              version "0.10.0"
              # The universal ZIP.
              sha256 "\(digest)"

              on_arm do
                sha256 "\(arm)"

                url "https://example.com/arm64.zip"
              end
              on_intel do
                sha256 "\(intel)"

                url "https://example.com/x86_64.zip"
              end
            end
            """.utf8)
        }
        let forARM = try HomebrewDesktopUpdate.parseRelease(chips(arm, intel), appleSilicon: true)
        precondition(forARM == .init(version: available, sha256: arm, variant: "-arm64"))
        let forIntel = try HomebrewDesktopUpdate.parseRelease(chips(arm, intel), appleSilicon: false)
        precondition(forIntel == .init(version: available, sha256: intel, variant: "-x86_64"))
        let fallback = try HomebrewDesktopUpdate.parseRelease(chips("broken", intel), appleSilicon: true)
        precondition(fallback == .init(version: available, sha256: digest),
                     "Without a usable checksum for the chip, use the universal ZIP")

        for invalid in [cask("0.10.0"), cask("0.10.0", sha256: digest.uppercased()), cask("0.10.0", sha256: String(digest.dropLast())),
                        cask("0.10.0", sha256: ":no_check")] {
            let announced = try HomebrewDesktopUpdate.parseRelease(invalid)
            precondition(announced == HomebrewDesktopUpdate.Release(version: available, sha256: nil),
                         "A Cask without a usable SHA-256 should announce the release without a digest to install")
        }

        for invalid in [cask("0.10.0-rc.1"), cask("../0.9.9"), Data("version :latest".utf8),
                        Data("<html>Not Found</html>".utf8)] {
            do {
                _ = try HomebrewDesktopUpdate.parseCask(invalid)
                preconditionFailure("Invalid Homebrew Cask version was accepted")
            } catch {}
        }
    }

    private static func cask(_ version: String, sha256: String? = nil) -> Data {
        Data("""
        cask "mdpress-desktop" do
          version "\(version)"
          \(sha256.map { #"sha256 "\#($0)""# } ?? "")
          url "https://github.com/yeasy/mdPress/releases/download/v#{version}/mdPress-macOS-#{version}.zip"
        end
        """.utf8)
    }

    @MainActor
    private static func verifyCopyFeedback() {
        let copy = DesktopUpdateCommandCopy()
        precondition(copy.feedback == nil)
        copy.copy { command in
            precondition(command == HomebrewDesktopUpdate.command)
            return true
        }
        precondition(copy.feedback == .copied, "A successful copy should show confirmation")
        copy.copy { _ in false }
        precondition(copy.feedback == .failed, "A failed write should not report a successful copy")
        copy.copy { _ in true }
        precondition(copy.feedback == .copied, "A failed copy should be retryable")
    }

    @MainActor
    private static func verifyInstallationAndRestart() async throws {
        let suite = "mdpress-install-fixtures-\(UUID())"
        let defaults = UserDefaults(suiteName: suite)!
        defer { defaults.removePersistentDomain(forName: suite) }
        let available = DesktopUpdateVersion("1.1.0")!
        let upgrade = UpgradeFeed()
        let updates = DesktopUpdates(installedVersion: DesktopUpdateVersion("1.0.0"), defaults: defaults,
                                     installUpdate: upgrade.install, fetchRelease: { .init(version: available, sha256: nil) })
        let installed = InstalledDesktopUpdate(version: DesktopUpdateVersion("1.2.0")!,
                                                           bundleURL: URL(fileURLWithPath: "/fixture/mdPress.app"))
        var quits = 0
        var scheduled: [URL] = []
        var confirmedVersions: [DesktopUpdateVersion] = []
        let quit = { quits += 1 }
        let schedule = { (url: URL) in scheduled.append(url) }
        let didSchedule = { (version: DesktopUpdateVersion) in
            precondition(scheduled == [installed.bundleURL], "Confirm the restart after scheduling it")
            confirmedVersions.append(version)
        }

        updates.checkManually()
        try await waitUntil { updates.notice == .available(available) }
        updates.installAndRestart(quit)
        updates.installAndRestart(quit)
        updates.checkManually()
        updates.dismissNotice()
        try await waitUntil { upgrade.requests.count == 1 }
        precondition(upgrade.requests == [available] && updates.notice == .installing && quits == 0)

        upgrade.finish(.failure(URLError(.cannotConnectToHost)))
        try await waitUntil { updates.notice == .installFailed(available) }
        precondition(quits == 0 && updates.scheduleRelaunchIfRequested(didSchedule: didSchedule, using: schedule) &&
                     scheduled.isEmpty && confirmedVersions.isEmpty)
        updates.installAndRestart(quit)
        try await waitUntil { upgrade.requests.count == 2 }
        upgrade.finish(.success(installed))
        try await waitUntil { updates.notice == .ready(installed) }
        precondition(quits == 1 && updates.isRestarting && scheduled.isEmpty,
                     "A successful installation must request Quit automatically")
        updates.restart(quit)
        precondition(quits == 1, "An ongoing restart must not request Quit again")

        updates.cancelRestart()
        precondition(!updates.isRestarting && updates.scheduleRelaunchIfRequested(didSchedule: didSchedule, using: schedule) &&
                     scheduled.isEmpty && confirmedVersions.isEmpty,
                     "Canceling Quit must keep the existing session running")
        updates.restart(quit)
        precondition(!updates.scheduleRelaunchIfRequested(didSchedule: didSchedule) { _ in throw URLError(.fileDoesNotExist) })
        precondition(updates.notice == .restartFailed(installed) && confirmedVersions.isEmpty)
        updates.restart(quit)
        precondition(updates.scheduleRelaunchIfRequested(didSchedule: didSchedule, using: schedule))
        precondition(updates.scheduleRelaunchIfRequested(didSchedule: didSchedule, using: schedule))
        precondition(quits == 3 && scheduled == [installed.bundleURL] && confirmedVersions == [installed.version],
                     "Confirm one restart with the actual installed version after Quit is approved")
    }

    @MainActor
    private static func verifyChecks() async throws {
        let suite = "mdpress-update-fixtures-\(UUID())"
        let defaults = UserDefaults(suiteName: suite)!
        defer { defaults.removePersistentDomain(forName: suite) }
        let unmanaged = DesktopUpdates(installedVersion: nil, defaults: defaults) {
            preconditionFailure("An unmanaged copy checked the Homebrew channel")
        }
        unmanaged.checkManually()
        unmanaged.checkAutomatically()

        let installed = DesktopUpdateVersion("0.9.9")!
        let available = DesktopUpdateVersion("0.10.0")!
        let newer = DesktopUpdateVersion("0.10.1")!
        var now = Date(timeIntervalSince1970: 1_000_000)
        let feed = UpdateFeed()
        func openApp() -> DesktopUpdates {
            DesktopUpdates(installedVersion: installed, defaults: defaults, now: { now }, currentNoticeLifetime: .milliseconds(200),
                           fetchRelease: { .init(version: try await feed.fetch(), sha256: nil) })
        }

        let first = openApp()
        precondition(first.automaticallyChecks)
        first.checkAutomatically()
        try await waitUntil { feed.requests == 1 }
        precondition(first.notice == nil, "A background check displayed progress")
        first.checkAutomatically()
        first.checkManually()
        precondition(first.notice == .checking)
        feed.finish(.success(available))
        try await waitUntil { first.notice == .available(available) }
        first.dismissNotice()

        let reopened = openApp()
        reopened.checkAutomatically()
        try await Task.sleep(for: .milliseconds(20))
        precondition(feed.requests == 1, "Relaunch bypassed the daily limit")
        now += 24 * 60 * 60
        reopened.checkAutomatically()
        try await waitUntil { feed.requests == 2 }
        var notices: [DesktopUpdates.Notice] = []
        let observation = reopened.$notice.compactMap { $0 }.sink { notices.append($0) }
        defer { observation.cancel() }
        feed.finish(.success(available))

        now += 24 * 60 * 60
        try await waitUntil {
            reopened.checkAutomatically()
            return feed.requests == 3
        }
        feed.finish(.success(newer))
        try await waitUntil { reopened.notice == .available(newer) }
        precondition(notices == [.available(newer)], "Dismissal was lost or hid a newer version")
        reopened.dismissNotice()

        now += 24 * 60 * 60
        reopened.checkAutomatically()
        try await waitUntil { feed.requests == 4 }
        reopened.automaticallyChecks = false
        feed.finish(.success(DesktopUpdateVersion("0.10.2")!))

        let disabled = openApp()
        precondition(!disabled.automaticallyChecks, "Opt-out was lost at relaunch")
        now += 24 * 60 * 60
        disabled.checkAutomatically()
        try await Task.sleep(for: .milliseconds(20))
        precondition(feed.requests == 4, "Automatic check ran after opt-out")
        disabled.checkManually()
        try await waitUntil { feed.requests == 5 }
        feed.finish(.failure(URLError(.notConnectedToInternet)))
        try await waitUntil { disabled.notice == .unavailable }
        disabled.checkManually()
        try await waitUntil { feed.requests == 6 }
        feed.finish(.success(installed))
        try await waitUntil { disabled.notice == .current }
        try await waitUntil { disabled.notice == nil }
        precondition(notices == [.available(newer)], "A pending automatic check published after opt-out")
    }

    @MainActor
    static func waitUntil(_ condition: () -> Bool) async throws {
        let clock = ContinuousClock()
        let deadline = clock.now + .seconds(2)
        while !condition() {
            precondition(clock.now < deadline, "Expected update check state was not reached")
            try await Task.sleep(for: .milliseconds(5))
        }
    }
}

@MainActor
private final class UpdateFeed {
    private(set) var requests = 0
    private var pending: CheckedContinuation<DesktopUpdateVersion, Error>?

    func fetch() async throws -> DesktopUpdateVersion {
        precondition(pending == nil, "Update checks overlapped")
        requests += 1
        return try await withCheckedThrowingContinuation { pending = $0 }
    }

    func finish(_ result: Result<DesktopUpdateVersion, Error>) {
        let request = pending!
        pending = nil
        request.resume(with: result)
    }
}

@MainActor
private final class UpgradeFeed {
    private(set) var requests: [DesktopUpdateVersion] = []
    private var pending: CheckedContinuation<InstalledDesktopUpdate, Error>?

    func install(_ release: HomebrewDesktopUpdate.Release) async throws -> InstalledDesktopUpdate {
        precondition(pending == nil, "Installations overlapped")
        requests.append(release.version)
        return try await withCheckedThrowingContinuation { pending = $0 }
    }

    func finish(_ result: Result<InstalledDesktopUpdate, Error>) {
        let request = pending!
        pending = nil
        request.resume(with: result)
    }
}

import Combine
import Foundation

@main
struct DesktopUpdateWorkflows {
    @MainActor
    static func main() async throws {
        try await verifyDesktopUpdateRelaunch()
        try verifyVersions()
        try verifyInstallChannel()
        verifyCopyFeedback()
        try await verifyChecks()
        try await verifyInstallationAndRestart()
        try await verifyHomebrewUpgrade()
    }

    private static func verifyVersions() throws {
        let installed = DesktopUpdateVersion("0.9.9")!
        let available = try HomebrewDesktopUpdate.parseFormula(formula("0.10.0"))
        precondition(installed < available && available.description == "0.10.0")

        for invalid in [formula("0.10.0-rc.1"), formula("0.10.0", archiveVersion: "0.9.9"),
                        Data("<html>Not Found</html>".utf8)] {
            do {
                _ = try HomebrewDesktopUpdate.parseFormula(invalid)
                preconditionFailure("Invalid Homebrew formula was accepted")
            } catch {}
        }
    }

    private static func formula(_ version: String, archiveVersion: String? = nil) -> Data {
        Data("""
        class Mdpress < Formula
          url "https://github.com/yeasy/mdPress/releases/download/v\(version)/mdpress-\(archiveVersion ?? version).tar.gz"
        end
        """.utf8)
    }

    private static func verifyInstallChannel() throws {
        let files = FileManager.default
        let root = files.temporaryDirectory.appendingPathComponent(UUID().uuidString, isDirectory: true)
        let keg = root.appendingPathComponent("Cellar/mdpress/0.9.9", isDirectory: true)
        let bundle = keg.appendingPathComponent("mdPress.app", isDirectory: true)
        let receipt = keg.appendingPathComponent("INSTALL_RECEIPT.json")
        try files.createDirectory(at: bundle, withIntermediateDirectories: true)
        defer { try? files.removeItem(at: root) }

        precondition(!HomebrewDesktopUpdate.manages(bundle), "A keg without a receipt was accepted")
        try Data(#"{"source":{"tap":"other/tap","spec":"stable"}}"#.utf8).write(to: receipt)
        precondition(!HomebrewDesktopUpdate.manages(bundle), "An unrelated tap was accepted")
        try Data(#"{"source":{"tap":"yeasy/tap","spec":"head"}}"#.utf8).write(to: receipt)
        precondition(!HomebrewDesktopUpdate.manages(bundle), "A development keg was accepted")
        try Data(#"{"source":{"tap":"yeasy/tap","spec":"stable"}}"#.utf8).write(to: receipt)
        precondition(HomebrewDesktopUpdate.manages(bundle))

        let opt = root.appendingPathComponent("opt/mdpress", isDirectory: true)
        try files.createDirectory(at: opt.deletingLastPathComponent(), withIntermediateDirectories: true)
        try files.createSymbolicLink(at: opt, withDestinationURL: keg)
        precondition(HomebrewDesktopUpdate.manages(opt.appendingPathComponent("mdPress.app")))
        let copy = root.appendingPathComponent("mdPress.app")
        try files.copyItem(at: bundle, to: copy)
        precondition(!HomebrewDesktopUpdate.manages(copy), "An unmanaged copy was accepted")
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
                                     installUpdate: upgrade.install, fetchVersion: { available })
        let installed = HomebrewDesktopInstallation.Update(version: available, bundleURL: URL(fileURLWithPath: "/fixture/mdPress.app"))
        var quits = 0
        var scheduled: [URL] = []
        let quit = { quits += 1 }
        let schedule = { (url: URL) in scheduled.append(url) }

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
        precondition(quits == 0)
        updates.installAndRestart(quit)
        try await waitUntil { upgrade.requests.count == 2 }
        upgrade.finish(.success(installed))
        try await waitUntil { updates.notice == .ready(installed) }
        precondition(quits == 1 && scheduled.isEmpty)

        updates.cancelRestart()
        precondition(updates.scheduleRelaunchIfRequested(using: schedule) && scheduled.isEmpty,
                     "Canceling Quit must keep the existing session running")
        updates.restart(quit)
        precondition(!updates.scheduleRelaunchIfRequested { _ in throw URLError(.fileDoesNotExist) })
        precondition(updates.notice == .restartFailed(installed))
        updates.restart(quit)
        precondition(updates.scheduleRelaunchIfRequested(using: schedule))
        precondition(updates.scheduleRelaunchIfRequested(using: schedule))
        precondition(quits == 3 && scheduled == [installed.bundleURL], "Schedule one restart only after Quit is approved")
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
            DesktopUpdates(installedVersion: installed, defaults: defaults, now: { now }, fetchVersion: feed.fetch)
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
        precondition(notices == [.available(newer)], "A pending automatic check published after opt-out")
    }

    @MainActor
    private static func waitUntil(_ condition: () -> Bool) async throws {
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
    private var pending: CheckedContinuation<HomebrewDesktopInstallation.Update, Error>?

    func install(_ version: DesktopUpdateVersion) async throws -> HomebrewDesktopInstallation.Update {
        precondition(pending == nil, "Installations overlapped")
        requests.append(version)
        return try await withCheckedThrowingContinuation { pending = $0 }
    }

    func finish(_ result: Result<HomebrewDesktopInstallation.Update, Error>) {
        let request = pending!
        pending = nil
        request.resume(with: result)
    }
}

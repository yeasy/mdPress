import Darwin
import Foundation

@MainActor
func verifyHomebrewUpgrade() async throws {
    let files = FileManager.default
    let root = files.temporaryDirectory.appendingPathComponent("mdpress Homebrew update \(UUID())", isDirectory: true)
    try files.createDirectory(at: root, withIntermediateDirectories: true, attributes: [.posixPermissions: 0o700])
    defer { try? files.removeItem(at: root) }

    let installed = DesktopUpdateVersion("0.16.7")!
    let announced = DesktopUpdateVersion("0.16.8")!
    let newer = DesktopUpdateVersion("0.16.9")!
    let normal = try DesktopBrewFixture(root: root.appendingPathComponent("normal"))
    try normal.writeBundle(version: installed)
    precondition(normal.installation() == nil, "A copy without a Cask receipt should not trigger Homebrew updates")
    try normal.register(version: installed, tap: "other/tap")
    precondition(normal.installation() == nil, "A Cask from an unrelated tap was accepted")
    try normal.register(version: installed)
    let copy = root.appendingPathComponent("mdPress.app")
    try files.copyItem(at: normal.app, to: copy)
    precondition(normal.installation(bundleURL: copy) == nil, "A manually unzipped copy was accepted")
    guard let installation = normal.installation() else {
        preconditionFailure("A Cask app installed in Applications should support in-app updates")
    }
    precondition(installation.installedVersion == installed && installation.canUpgrade)

    try normal.prepareUpgrade(to: newer)
    let update = HomebrewDesktopInstallation.Update(version: newer, bundleURL: normal.app.resolvingSymlinksInPath())
    let quarantineRecord = Array("0081;648F76FD;Homebrew Cask;".utf8)
    let quarantineStatus = normal.app.path.withCString { path in
        quarantineRecord.withUnsafeBytes {
            setxattr(path, "com.apple.quarantine", $0.baseAddress, $0.count, 0, 0)
        }
    }
    precondition(quarantineStatus == 0)
    let suite = "mdpress-homebrew-restart-\(UUID())"
    let defaults = UserDefaults(suiteName: suite)!
    defer { defaults.removePersistentDomain(forName: suite) }
    let updater = DesktopUpdates(installedVersion: installed, defaults: defaults,
                                 installUpdate: { try await installation.upgrade(toAtLeast: $0.version) },
                                 fetchRelease: { .init(version: announced, sha256: nil) })
    updater.checkManually()
    try await DesktopUpdateWorkflows.waitUntil { updater.notice == .available(announced) }
    var quitCount = 0
    updater.installAndRestart { quitCount += 1 }
    try await DesktopUpdateWorkflows.waitUntil { updater.notice == .ready(update) }
    precondition(quitCount == 1 && updater.isRestarting, "A quarantine attribute must not prompt for a second click in mdPress")
    var reopenedBundle: URL?
    precondition(updater.scheduleRelaunchIfRequested(using: { reopenedBundle = $0 }))
    precondition(reopenedBundle == update.bundleURL, "Hand the quarantined app to the normal macOS launcher")
    let retainedQuarantine = normal.app.path.withCString { getxattr($0, "com.apple.quarantine", nil, 0, 0, 0) }
    precondition(retainedQuarantine == quarantineRecord.count, "The quarantine attribute must remain in place for macOS")

    let successfulCommands = try normal.invocations()
    precondition(successfulCommands == ["update", "upgrade --cask --no-quit yeasy/tap/mdpress-desktop"])
    let alreadyInstalled = try await installation.upgrade(toAtLeast: announced)
    precondition(alreadyInstalled == update)
    let repeatedCommands = try normal.invocations()
    precondition(repeatedCommands == successfulCommands, "An already installed update should just restart")

    let custom = try DesktopBrewFixture(root: root.appendingPathComponent("custom"), appDirectory: "Other Apps")
    try custom.writeBundle(version: installed)
    try custom.register(version: installed)
    guard let customInstallation = custom.installation() else {
        preconditionFailure("The Cask should support apps installed with --appdir")
    }

    try custom.prepareUpgrade(to: newer, failure: "update")
    do {
        _ = try await customInstallation.upgrade(toAtLeast: announced)
        preconditionFailure("A Homebrew update failure must stop the upgrade")
    } catch HomebrewDesktopInstallation.UpgradeError.commandFailed("update", 29) {}
    let failedCommands = try custom.invocations()
    precondition(failedCommands == ["update"], "Do not run upgrade after a failed update")

    try custom.prepareUpgrade(to: newer, failure: "upgrade")
    do {
        _ = try await customInstallation.upgrade(toAtLeast: announced)
        preconditionFailure("A Homebrew upgrade failure must not produce a relaunch target")
    } catch HomebrewDesktopInstallation.UpgradeError.commandFailed("upgrade", 29) {}

    try custom.prepareUpgrade(to: nil)
    do {
        _ = try await customInstallation.upgrade(toAtLeast: announced)
        preconditionFailure("A successful exit with no newer installation must not trigger relaunch")
    } catch HomebrewDesktopInstallation.UpgradeError.updateNotInstalled {}

    try custom.prepareUpgrade(to: announced, identifier: "example.other-app")
    do {
        _ = try await customInstallation.upgrade(toAtLeast: announced)
        preconditionFailure("A replacement with a different bundle identity must not be launched")
    } catch HomebrewDesktopInstallation.UpgradeError.updateNotInstalled {}

    try custom.prepareUpgrade(to: newer, target: normal.app)
    do {
        _ = try await customInstallation.upgrade(toAtLeast: announced)
        preconditionFailure("A staged app pointing elsewhere must not be launched")
    } catch HomebrewDesktopInstallation.UpgradeError.updateNotInstalled {}

    try custom.prepareUpgrade(to: newer, registeredVersion: announced)
    do {
        _ = try await customInstallation.upgrade(toAtLeast: announced)
        preconditionFailure("A Cask receipt and the installed bundle must agree on the version")
    } catch HomebrewDesktopInstallation.UpgradeError.updateNotInstalled {}

    try custom.prepareUpgrade(to: newer)
    let customUpdate = try await customInstallation.upgrade(toAtLeast: announced)
    precondition(customUpdate.bundleURL.path == custom.app.resolvingSymlinksInPath().path)
}

private struct DesktopBrewFixture {
    static let identifier = "io.github.yeasy.mdpress.desktop"
    let prefix: URL
    let app: URL
    var caskroom: URL { prefix.appendingPathComponent("Caskroom/mdpress-desktop") }

    init(root: URL, appDirectory: String = "Applications") throws {
        let homebrew = root.appendingPathComponent("homebrew", isDirectory: true)
        prefix = homebrew
        app = root.appendingPathComponent("\(appDirectory)/mdPress.app", isDirectory: true)
        let files = FileManager.default
        let bin = homebrew.appendingPathComponent("bin", isDirectory: true)
        try files.createDirectory(at: bin, withIntermediateDirectories: true)
        let brew = bin.appendingPathComponent("brew")
        try Data(#"""
            #!/bin/sh
            set -eu
            test "$PWD" = "$(cd "$(dirname "$0")/.." && pwd -P)"
            test "$NONINTERACTIVE:$HOMEBREW_NO_SUDO:$HOMEBREW_NO_AUTO_UPDATE" = '1:1:1'
            test "$GIT_TERMINAL_PROMPT" = 0
            test ! -t 0
            printf '%s\n' "$*" >> invocations
            if [ "$(cat fail-step)" = "$1" ]; then exit 29; fi
            case "$1" in
                update) test "$#" -eq 1 ;;
                upgrade)
                    test "$#" -eq 4 && test "$2" = '--cask' && test "$3" = '--no-quit' \
                        && test "$4" = 'yeasy/tap/mdpress-desktop' || exit 31
                    if [ -s new-receipt ]; then
                        /bin/cp new-plist "$(cat upgrade-app)/Contents/Info.plist"
                        cask=Caskroom/mdpress-desktop
                        staged="$cask/$(cat upgrade-version)"
                        /bin/mkdir -p "$staged"
                        /bin/ln -sfn "$(cat upgrade-target)" "$staged/mdPress.app"
                        /bin/cp new-receipt "$cask/.metadata/INSTALL_RECEIPT.json"
                    fi
                    ;;
                *) exit 32 ;;
            esac
            """#.utf8).write(to: brew)
        try files.setAttributes([.posixPermissions: 0o700], ofItemAtPath: brew.path)
    }

    func installation(bundleURL: URL? = nil) -> HomebrewDesktopInstallation? {
        guard let bundle = Bundle(url: bundleURL ?? app) else { return nil }
        return HomebrewDesktopInstallation(bundle: bundle, prefixes: [prefix])
    }

    private func receipt(version: DesktopUpdateVersion, tap: String = "yeasy/tap") throws -> Data {
        try JSONSerialization.data(withJSONObject: ["source": ["tap": tap, "version": version.description]])
    }

    func register(version: DesktopUpdateVersion, tap: String = "yeasy/tap") throws {
        let files = FileManager.default
        let staged = caskroom.appendingPathComponent(version.description, isDirectory: true)
        let metadata = caskroom.appendingPathComponent(".metadata", isDirectory: true)
        try files.createDirectory(at: metadata, withIntermediateDirectories: true)
        try files.createDirectory(at: staged, withIntermediateDirectories: true)
        let link = staged.appendingPathComponent("mdPress.app")
        if !files.fileExists(atPath: link.path) {
            try files.createSymbolicLink(at: link, withDestinationURL: app)
        }
        try receipt(version: version, tap: tap).write(to: metadata.appendingPathComponent("INSTALL_RECEIPT.json"))
    }

    private func plist(version: DesktopUpdateVersion, identifier: String) throws -> Data {
        try PropertyListSerialization.data(fromPropertyList: [
            "CFBundleIdentifier": identifier,
            "CFBundleExecutable": "MDPress",
            "CFBundlePackageType": "APPL",
            "CFBundleShortVersionString": version.description,
        ], format: .xml, options: 0)
    }

    func writeBundle(version: DesktopUpdateVersion) throws {
        let files = FileManager.default
        let contents = app.appendingPathComponent("Contents", isDirectory: true)
        let executables = contents.appendingPathComponent("MacOS", isDirectory: true)
        try files.createDirectory(at: executables, withIntermediateDirectories: true)
        try plist(version: version, identifier: Self.identifier).write(to: contents.appendingPathComponent("Info.plist"))
        let executable = executables.appendingPathComponent("MDPress")
        try Data("#!/bin/sh\nexit 0\n".utf8).write(to: executable)
        try files.setAttributes([.posixPermissions: 0o700], ofItemAtPath: executable.path)
    }

    func prepareUpgrade(to version: DesktopUpdateVersion?, failure: String = "", identifier: String = Self.identifier,
                        target: URL? = nil, registeredVersion: DesktopUpdateVersion? = nil) throws {
        try Data(failure.utf8).write(to: prefix.appendingPathComponent("fail-step"))
        let newReceipt = prefix.appendingPathComponent("new-receipt")
        guard let version else {
            try Data().write(to: newReceipt)
            return
        }

        let registered = registeredVersion ?? version
        try receipt(version: registered).write(to: newReceipt)
        try plist(version: version, identifier: identifier).write(to: prefix.appendingPathComponent("new-plist"))
        try Data(registered.description.utf8).write(to: prefix.appendingPathComponent("upgrade-version"))
        try Data(app.path.utf8).write(to: prefix.appendingPathComponent("upgrade-app"))
        try Data((target ?? app).path.utf8).write(to: prefix.appendingPathComponent("upgrade-target"))
    }

    func invocations() throws -> [String] {
        try String(contentsOf: prefix.appendingPathComponent("invocations"), encoding: .utf8)
            .split(whereSeparator: \.isNewline).map(String.init)
    }
}

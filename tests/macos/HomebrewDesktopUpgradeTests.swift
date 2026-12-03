import Foundation

func verifyHomebrewUpgrade() async throws {
    let files = FileManager.default
    let root = files.temporaryDirectory.appendingPathComponent("mdpress Homebrew update \(UUID())", isDirectory: true)
    try files.createDirectory(at: root, withIntermediateDirectories: true, attributes: [.posixPermissions: 0o700])
    defer { try? files.removeItem(at: root) }

    let installed = DesktopUpdateVersion("0.16.6")!
    let announced = DesktopUpdateVersion("0.16.7")!
    let newer = DesktopUpdateVersion("0.16.8")!
    let normal = try DesktopBrewFixture(prefix: root.appendingPathComponent("normal"))
    let runningApp = try normal.makeBundle(version: installed)
    let newerApp = try normal.makeBundle(version: newer)
    try normal.link(runningApp)
    try normal.prepareUpgrade(to: newerApp)

    let finderApp = root.appendingPathComponent("mdPress.app")
    try files.createSymbolicLink(at: finderApp, withDestinationURL: normal.activeApp)
    guard let installation = HomebrewDesktopInstallation(bundleURL: finderApp) else {
        preconditionFailure("A Finder link to a stable Homebrew installation should support in-app updates")
    }

    let update = try await installation.upgrade(from: installed, toAtLeast: announced)
    precondition(update.version == newer)
    precondition(update.bundleURL.path == newerApp.resolvingSymlinksInPath().path)
    let successfulCommands = try normal.invocations()
    precondition(successfulCommands == ["update", "upgrade --formula yeasy/tap/mdpress"])
    precondition(files.fileExists(atPath: runningApp.path), "An update must retain the running app's keg")
    let alreadyInstalled = try await installation.upgrade(from: installed, toAtLeast: announced)
    precondition(alreadyInstalled == update)
    let repeatedCommands = try normal.invocations()
    precondition(repeatedCommands == successfulCommands, "An already installed update should just restart")

    let intel = try DesktopBrewFixture(prefix: root.appendingPathComponent("intel"), nestedCellar: true)
    let intelRunningApp = try intel.makeBundle(version: installed)
    let intelNewerApp = try intel.makeBundle(version: newer)
    try intel.link(intelRunningApp)
    guard let intelInstallation = HomebrewDesktopInstallation(bundleURL: intelRunningApp) else {
        preconditionFailure("The older Intel layout should use its prefix's brew and opt paths")
    }

    try intel.prepareUpgrade(to: intelNewerApp, failure: "update")
    do {
        _ = try await intelInstallation.upgrade(from: installed, toAtLeast: announced)
        preconditionFailure("A Homebrew update failure must stop the upgrade")
    } catch HomebrewDesktopInstallation.UpgradeError.commandFailed("update", 29) {}
    let failedCommands = try intel.invocations()
    precondition(failedCommands == ["update"], "Do not run upgrade after a failed update")
    precondition(intel.activeApp.resolvingSymlinksInPath().path == intelRunningApp.resolvingSymlinksInPath().path)

    try intel.prepareUpgrade(to: intelNewerApp, failure: "upgrade")
    do {
        _ = try await intelInstallation.upgrade(from: installed, toAtLeast: announced)
        preconditionFailure("A Homebrew upgrade failure must not produce a relaunch target")
    } catch HomebrewDesktopInstallation.UpgradeError.commandFailed("upgrade", 29) {}

    try intel.prepareUpgrade(to: nil)
    do {
        _ = try await intelInstallation.upgrade(from: installed, toAtLeast: announced)
        preconditionFailure("A successful exit with no newer installation must not trigger relaunch")
    } catch HomebrewDesktopInstallation.UpgradeError.updateNotInstalled {}

    let wrongBundle = try intel.makeBundle(version: announced, identifier: "example.other-app")
    try intel.prepareUpgrade(to: wrongBundle)
    do {
        _ = try await intelInstallation.upgrade(from: installed, toAtLeast: announced)
        preconditionFailure("A replacement with a different bundle identity must not be launched")
    } catch HomebrewDesktopInstallation.UpgradeError.updateNotInstalled {}

    try intel.prepareUpgrade(to: newerApp)
    do {
        _ = try await intelInstallation.upgrade(from: installed, toAtLeast: announced)
        preconditionFailure("A keg in another Homebrew prefix must not be launched")
    } catch HomebrewDesktopInstallation.UpgradeError.updateNotInstalled {}

    try intel.prepareUpgrade(to: intelNewerApp)
    let intelUpdate = try await intelInstallation.upgrade(from: installed, toAtLeast: announced)
    precondition(intelUpdate.bundleURL.path == intelNewerApp.resolvingSymlinksInPath().path)
}

private struct DesktopBrewFixture {
    let prefix: URL
    let cellar: URL
    var activeApp: URL { prefix.appendingPathComponent("opt/mdpress/mdPress.app", isDirectory: true) }

    init(prefix: URL, nestedCellar: Bool = false) throws {
        self.prefix = prefix
        cellar = prefix.appendingPathComponent(nestedCellar ? "Homebrew/Cellar" : "Cellar", isDirectory: true)
        let files = FileManager.default
        let bin = prefix.appendingPathComponent("bin", isDirectory: true)
        try files.createDirectory(at: bin, withIntermediateDirectories: true)
        try files.createDirectory(at: prefix.appendingPathComponent("opt", isDirectory: true), withIntermediateDirectories: true)
        let brew = bin.appendingPathComponent("brew")
        try Data(#"""
            #!/bin/sh
            set -eu
            test "$PWD" = "$(cd "$(dirname "$0")/.." && pwd -P)"
            test "$NONINTERACTIVE:$HOMEBREW_NO_SUDO:$HOMEBREW_NO_AUTO_UPDATE:$HOMEBREW_NO_INSTALL_CLEANUP" = '1:1:1:1'
            test "$GIT_TERMINAL_PROMPT" = 0
            test ! -t 0
            printf '%s\n' "$*" >> invocations
            if [ "$(cat fail-step)" = "$1" ]; then exit 29; fi
            case "$1" in
                update) test "$#" -eq 1 ;;
                upgrade)
                    test "$#" -eq 3 && test "$2" = '--formula' && test "$3" = 'yeasy/tap/mdpress' || exit 31
                    target=$(cat upgrade-target)
                    if [ -n "$target" ]; then
                        /bin/unlink opt/mdpress
                        /bin/ln -s "$target" opt/mdpress
                    fi
                    ;;
                *) exit 32 ;;
            esac
            """#.utf8).write(to: brew)
        try files.setAttributes([.posixPermissions: 0o700], ofItemAtPath: brew.path)
    }

    func makeBundle(version: DesktopUpdateVersion, identifier: String = "io.github.yeasy.mdpress.desktop") throws -> URL {
        let files = FileManager.default
        let keg = cellar.appendingPathComponent("mdpress/\(version)", isDirectory: true)
        let app = keg.appendingPathComponent("mdPress.app", isDirectory: true)
        let contents = app.appendingPathComponent("Contents", isDirectory: true)
        let executables = contents.appendingPathComponent("MacOS", isDirectory: true)
        try files.createDirectory(at: executables, withIntermediateDirectories: true)
        let info = try PropertyListSerialization.data(fromPropertyList: [
            "CFBundleIdentifier": identifier,
            "CFBundleExecutable": "MDPress",
            "CFBundlePackageType": "APPL",
            "CFBundleShortVersionString": version.description,
        ], format: .xml, options: 0)
        try info.write(to: contents.appendingPathComponent("Info.plist"))
        let executable = executables.appendingPathComponent("MDPress")
        try Data("#!/bin/sh\nexit 0\n".utf8).write(to: executable)
        try files.setAttributes([.posixPermissions: 0o700], ofItemAtPath: executable.path)
        try Data(#"{"source":{"tap":"yeasy/tap","spec":"stable"}}"#.utf8).write(to: keg.appendingPathComponent("INSTALL_RECEIPT.json"))
        return app
    }

    func link(_ app: URL) throws {
        try FileManager.default.createSymbolicLink(at: prefix.appendingPathComponent("opt/mdpress"),
                                                    withDestinationURL: app.deletingLastPathComponent())
    }

    func prepareUpgrade(to app: URL?, failure: String = "") throws {
        try Data((app?.deletingLastPathComponent().path ?? "").utf8).write(to: prefix.appendingPathComponent("upgrade-target"))
        try Data(failure.utf8).write(to: prefix.appendingPathComponent("fail-step"))
    }

    func invocations() throws -> [String] {
        try String(contentsOf: prefix.appendingPathComponent("invocations"), encoding: .utf8)
            .split(whereSeparator: \.isNewline).map(String.init)
    }
}

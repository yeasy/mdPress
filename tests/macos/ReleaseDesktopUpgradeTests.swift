import Darwin
import Foundation

@MainActor
func verifyReleaseUpgrade() async throws {
    let files = FileManager.default
    let root = files.temporaryDirectory.appendingPathComponent("mdpress release update \(UUID())", isDirectory: true)
    try files.createDirectory(at: root, withIntermediateDirectories: true)
    defer {
        _ = chmod(root.appendingPathComponent("Locked").path, 0o755)
        try? files.removeItem(at: root)
    }

    let identifier = "test.mdpress.\(UUID().uuidString)"
    let installed = DesktopUpdateVersion("0.17.14")!
    let newer = DesktopUpdateVersion("0.17.15")!
    let applications = root.appendingPathComponent("Applications", isDirectory: true)
    let app = applications.appendingPathComponent("mdPress.app", isDirectory: true)
    try writeApp(at: app, identifier: identifier, version: installed, marker: "old")

    let releases = root.appendingPathComponent("Releases", isDirectory: true)
    let goodZIP = try releaseZIP(in: releases.appendingPathComponent("good"), identifier: identifier, version: newer)
    let foreignZIP = try releaseZIP(in: releases.appendingPathComponent("foreign"), identifier: "test.other", version: newer)
    let staleZIP = try releaseZIP(in: releases.appendingPathComponent("stale"), identifier: identifier, version: installed)
    let goodDigest = try ReleaseDesktopInstallation.sha256(of: goodZIP)

    let feed = ReleaseFeed(version: newer, zip: goodZIP)
    guard let installation = ReleaseDesktopInstallation(bundle: Bundle(url: app)!, source: feed.source) else {
        preconditionFailure("A writable copy from the release ZIP should update itself")
    }
    precondition(installation.installedVersion == installed)

    func expectFailure(_ expected: ReleaseDesktopInstallation.UpgradeError, _ message: String) async {
        do {
            _ = try await installation.upgrade(to: feed.release)
            preconditionFailure(message)
        } catch let error as ReleaseDesktopInstallation.UpgradeError {
            precondition(error == expected, "\(message): \(error)")
        } catch {
            preconditionFailure("\(message): \(error)")
        }
        precondition(InstalledDesktopUpdate.isApp(at: app, identifier: identifier, version: installed),
                     "\(message), and must leave the installed app in place")
    }

    // The Cask and checksums.txt must agree, and the ZIP must match them.
    feed.cask = goodDigest
    feed.checksums = "\(String(repeating: "0", count: 64))  mdPress-macOS-\(newer).zip\n"
    await expectFailure(.checksumMismatch, "checksums.txt disagreeing with the Cask must stop the update")
    feed.checksums = "\(goodDigest)  mdPress-macOS-0.17.13.zip\n"
    await expectFailure(.missingChecksum, "A release without a checksum for the ZIP must stop the update")
    let digestCalls = feed.downloads
    let wrongDigest = String(repeating: "a", count: 64)
    feed.cask = wrongDigest
    feed.checksums = "\(wrongDigest)  mdPress-macOS-\(newer).zip\n"
    await expectFailure(.checksumMismatch, "A ZIP that does not match its published digest must not be installed")
    precondition(feed.downloads == digestCalls + 1)

    func expect(_ zip: URL, _ error: ReleaseDesktopInstallation.UpgradeError, _ message: String) async throws {
        feed.zip = zip
        let digest = try ReleaseDesktopInstallation.sha256(of: zip)
        feed.cask = digest
        feed.checksums = "\(digest)  mdPress-macOS-\(newer).zip\n"
        await expectFailure(error, message)
    }

    try await expect(foreignZIP, .invalidApp, "Another app in the release ZIP must not replace mdPress")
    try await expect(staleZIP, .invalidApp, "The ZIP must hold the version the Cask announced")

    feed.zip = goodZIP
    feed.cask = goodDigest
    feed.version = installed
    feed.checksums = "\(goodDigest)  mdPress-macOS-\(newer).zip\n"
    let downloadsBefore = feed.downloads
    await expectFailure(.noNewerRelease, "An already current Cask must not reinstall")
    precondition(feed.downloads == downloadsBefore, "Nothing should be downloaded without a newer release")
    feed.version = newer
    feed.cask = nil
    feed.checksums = "\(goodDigest)  mdPress-macOS-\(newer).zip\n"
    await expectFailure(.missingChecksum, "A Cask without a usable SHA-256 must not install the ZIP")
    precondition(feed.downloads == downloadsBefore, "Nothing should be downloaded without the Cask's SHA-256")

    // The swap moves the entry named mdPress.app, so it must be the app itself.
    let linked = releases.appendingPathComponent("linked", isDirectory: true)
    try files.createDirectory(at: linked.appendingPathComponent("payload"), withIntermediateDirectories: true)
    try files.copyItem(at: releases.appendingPathComponent("good/mdPress.app"),
                       to: linked.appendingPathComponent("payload/mdPress.app"))
    try files.createSymbolicLink(atPath: linked.appendingPathComponent("mdPress.app").path,
                                 withDestinationPath: "payload/mdPress.app")
    let linkedZIP = releases.appendingPathComponent("linked.zip")
    let zipper = try Process.run(URL(fileURLWithPath: "/usr/bin/ditto"), arguments: ["-c", "-k", linked.path, linkedZIP.path])
    zipper.waitUntilExit()
    precondition(zipper.terminationStatus == 0)
    try await expect(linkedZIP, .invalidApp, "A symlink named mdPress.app must not replace the app")
    feed.zip = goodZIP
    feed.cask = goodDigest

    feed.version = newer
    feed.checksums = """
    \(String(repeating: "1", count: 64))  mdpress_\(newer)_darwin_arm64.tar.gz
    \(goodDigest)  mdPress-macOS-\(newer).zip

    """
    let update = try await installation.upgrade(to: feed.release)
    precondition(update == InstalledDesktopUpdate(version: newer, bundleURL: app.resolvingSymlinksInPath()))
    precondition(InstalledDesktopUpdate.isApp(at: app, identifier: identifier, version: newer),
                 "The new release should be in the place of the old app")
    let marker = try String(contentsOf: app.appendingPathComponent("Contents/Resources/marker"), encoding: .utf8)
    precondition(marker == "new", "The old app's files must not remain inside the new one")
    let remaining = try files.contentsOfDirectory(atPath: applications.path)
    precondition(remaining == ["mdPress.app"],
                 "Updating must not leave the old copy or the download beside the app")
    precondition(feed.requests == [
        "https://github.com/yeasy/mdPress/releases/download/v0.17.15/checksums.txt",
        "https://github.com/yeasy/mdPress/releases/download/v0.17.15/mdPress-macOS-0.17.15.zip",
    ], "Fetch the release ZIP and its checksums from the announced tag: \(feed.requests)")

    // On the next update, the ZIP for this Mac's chip replaces the universal app.
    try files.removeItem(at: app)
    try writeApp(at: app, identifier: identifier, version: installed, marker: "old")
    feed.variant = "-arm64"
    feed.checksums = """
    \(wrongDigest)  mdPress-macOS-\(newer).zip
    \(goodDigest)  mdPress-macOS-\(newer)-arm64.zip

    """
    let chipUpdate = try await installation.upgrade(to: feed.release)
    precondition(chipUpdate == update)
    precondition(feed.requests.last == "https://github.com/yeasy/mdPress/releases/download/v0.17.15/mdPress-macOS-0.17.15-arm64.zip",
                 "Fetch the ZIP for the chip: \(feed.requests)")

    // Copies that cannot replace themselves keep pointing at the download.
    let locked = root.appendingPathComponent("Locked", isDirectory: true)
    let lockedApp = locked.appendingPathComponent("mdPress.app", isDirectory: true)
    try writeApp(at: lockedApp, identifier: identifier, version: installed, marker: "old")
    precondition(chmod(locked.path, 0o555) == 0)
    precondition(ReleaseDesktopInstallation(bundle: Bundle(url: lockedApp)!, source: feed.source) == nil,
                 "A copy in a folder this user cannot write must not offer to update itself")
    let translocated = root.appendingPathComponent("AppTranslocation/ABC/d/mdPress.app", isDirectory: true)
    try writeApp(at: translocated, identifier: identifier, version: installed, marker: "old")
    precondition(ReleaseDesktopInstallation(bundle: Bundle(url: translocated)!, source: feed.source) == nil,
                 "A translocated copy must not offer to update itself")
    let development = root.appendingPathComponent("Development/mdPress.app", isDirectory: true)
    try writeApp(at: development, identifier: identifier, version: nil, marker: "old")
    precondition(ReleaseDesktopInstallation(bundle: Bundle(url: development)!, source: feed.source) == nil,
                 "A development build must not update itself")
}

private func writeApp(at app: URL, identifier: String, version: DesktopUpdateVersion?, marker: String) throws {
    let contents = app.appendingPathComponent("Contents", isDirectory: true)
    let executables = contents.appendingPathComponent("MacOS", isDirectory: true)
    let resources = contents.appendingPathComponent("Resources", isDirectory: true)
    try FileManager.default.createDirectory(at: executables, withIntermediateDirectories: true)
    try FileManager.default.createDirectory(at: resources, withIntermediateDirectories: true)
    let plist: [String: Any] = ["CFBundleIdentifier": identifier, "CFBundleExecutable": "MDPress",
                                "CFBundleShortVersionString": version?.description ?? "0.17.15-dev"]
    try PropertyListSerialization.data(fromPropertyList: plist, format: .xml, options: 0)
        .write(to: contents.appendingPathComponent("Info.plist"))
    let executable = executables.appendingPathComponent("MDPress")
    try Data("#!/bin/sh\n".utf8).write(to: executable)
    try FileManager.default.setAttributes([.posixPermissions: 0o755], ofItemAtPath: executable.path)
    try Data(marker.utf8).write(to: resources.appendingPathComponent("marker"))
}

/// Builds a release ZIP the way the release workflow does.
private func releaseZIP(in folder: URL, identifier: String, version: DesktopUpdateVersion) throws -> URL {
    let app = folder.appendingPathComponent("mdPress.app", isDirectory: true)
    try writeApp(at: app, identifier: identifier, version: version, marker: "new")
    let zip = folder.appendingPathComponent("mdPress.zip")
    let ditto = try Process.run(URL(fileURLWithPath: "/usr/bin/ditto"), arguments: ["-c", "-k", "--keepParent", app.path, zip.path])
    ditto.waitUntilExit()
    precondition(ditto.terminationStatus == 0)
    return zip
}

@MainActor
private final class ReleaseFeed {
    var version: DesktopUpdateVersion
    var zip: URL
    var cask: String? = ""
    var variant = ""
    var checksums = ""
    private(set) var requests: [String] = []
    private(set) var downloads = 0

    init(version: DesktopUpdateVersion, zip: URL) {
        self.version = version
        self.zip = zip
    }

    /// The release the update check announced.
    var release: HomebrewDesktopUpdate.Release { HomebrewDesktopUpdate.Release(version: version, sha256: cask, variant: variant) }

    var source: ReleaseDesktopInstallation.Source {
        ReleaseDesktopInstallation.Source(
            data: { [self] url in
                requests = [url.absoluteString]
                return Data(checksums.utf8)
            },
            download: { [self] url, destination in
                requests.append(url.absoluteString)
                downloads += 1
                try FileManager.default.copyItem(at: zip, to: destination)
            })
    }
}

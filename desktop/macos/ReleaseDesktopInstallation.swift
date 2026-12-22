import CryptoKit
import Darwin
import Foundation
import OSLog

/// A copy of mdPress installed from the release ZIP, which updates itself:
/// it downloads the new release ZIP from GitHub, checks it, and swaps the new
/// app into the place of the running one, ready to reopen.
///
/// The ZIP must match the SHA-256 that two separately published files give
/// for it: the tap's Cask, pushed with its own token, and the release's
/// checksums.txt. Replacing the download means replacing both.
struct ReleaseDesktopInstallation {
    enum UpgradeError: Error, Equatable {
        case noNewerRelease
        case missingChecksum
        case checksumMismatch
        case extractionFailed(Int32)
        case invalidApp
        case replaceFailed(Int32)
    }

    /// Where the installer downloads the release. Tests stand in for GitHub.
    struct Source {
        var data: (URL) async throws -> Data
        /// Downloads the first URL to the file at the second, which does not exist yet.
        var download: (URL, URL) async throws -> Void

        static let github = Source(
            data: { url in
                let request = URLRequest(url: url, cachePolicy: .reloadIgnoringLocalCacheData, timeoutInterval: 30)
                let (data, response) = try await URLSession.shared.data(for: request)
                guard (response as? HTTPURLResponse)?.statusCode == 200 else { throw URLError(.badServerResponse) }
                return data
            },
            download: { url, destination in
                let request = URLRequest(url: url, cachePolicy: .reloadIgnoringLocalCacheData, timeoutInterval: 60)
                let (file, response) = try await URLSession.shared.download(for: request)
                defer { try? FileManager.default.removeItem(at: file) }
                guard (response as? HTTPURLResponse)?.statusCode == 200 else { throw URLError(.badServerResponse) }
                try FileManager.default.moveItem(at: file, to: destination)
            })
    }

    static let releases = URL(string: "https://github.com/yeasy/mdPress/releases/download")!
    private static let logger = Logger(subsystem: "io.github.yeasy.mdpress.desktop", category: "ReleaseUpdate")

    let installedVersion: DesktopUpdateVersion
    let bundleURL: URL
    private let bundleIdentifier: String
    private let source: Source

    /// Nil for a development build, and for a copy that cannot replace itself:
    /// one macOS runs from a read-only translocated path because it was opened
    /// where it was downloaded, or one in a folder this user cannot write.
    init?(bundle: Bundle, source: Source = .github) {
        let bundleURL = bundle.bundleURL.resolvingSymlinksInPath()
        guard bundleURL.pathExtension == "app", let bundleIdentifier = bundle.bundleIdentifier,
              let installedVersion = DesktopUpdates.releaseVersion(of: bundle),
              !bundleURL.pathComponents.contains("AppTranslocation"),
              // Moving a folder to another parent rewrites its "..", so the
              // app itself must be writable as well as the folder it is in.
              access(bundleURL.path, W_OK) == 0,
              access(bundleURL.deletingLastPathComponent().path, W_OK) == 0 else { return nil }
        self.bundleURL = bundleURL
        self.bundleIdentifier = bundleIdentifier
        self.installedVersion = installedVersion
        self.source = source
    }

    /// Installs `release`, the one the update check read from the Cask.
    func upgrade(to release: HomebrewDesktopUpdate.Release) async throws -> InstalledDesktopUpdate {
        guard release.version > installedVersion else { throw UpgradeError.noNewerRelease }
        guard let digest = release.sha256 else { throw UpgradeError.missingChecksum }

        let name = "mdPress-macOS-\(release.version)\(release.variant).zip"
        let folder = Self.releases.appendingPathComponent("v\(release.version)", isDirectory: true)
        let checksums = try await source.data(folder.appendingPathComponent("checksums.txt"))
        guard let published = Self.checksum(of: name, in: checksums) else { throw UpgradeError.missingChecksum }
        guard published == digest else { throw UpgradeError.checksumMismatch }

        // Stage on the app's own volume, so the new app can be swapped in atomically.
        let files = FileManager.default
        let staging = try files.url(for: .itemReplacementDirectory, in: .userDomainMask,
                                    appropriateFor: bundleURL, create: true)
        defer { try? files.removeItem(at: staging) }
        let archive = staging.appendingPathComponent(name)
        try await source.download(folder.appendingPathComponent(name), archive)
        guard try Self.sha256(of: archive) == digest else { throw UpgradeError.checksumMismatch }

        let expanded = staging.appendingPathComponent("expanded", isDirectory: true)
        try await Self.expand(archive, into: expanded)
        let app = expanded.appendingPathComponent("mdPress.app", isDirectory: true)
        // isApp reads through symlinks, but the swap moves the entry itself.
        guard (try? files.attributesOfItem(atPath: app.path)[.type] as? FileAttributeType) == .typeDirectory,
              InstalledDesktopUpdate.isApp(at: app, identifier: bundleIdentifier, version: release.version) else {
            throw UpgradeError.invalidApp
        }

        // The running app keeps its open files; the old bundle lands in the
        // staging folder and goes with it. The new app keeps the old name.
        guard renamex_np(app.path, bundleURL.path, UInt32(RENAME_SWAP)) == 0 else {
            let error = errno
            Self.logger.error("Could not replace mdPress: \(String(cString: strerror(error)), privacy: .public)")
            throw UpgradeError.replaceFailed(error)
        }
        return InstalledDesktopUpdate(version: release.version, bundleURL: bundleURL)
    }

    /// The SHA-256 that a `sha256sum` listing gives for `name`.
    static func checksum(of name: String, in listing: Data) -> String? {
        for line in String(decoding: listing, as: UTF8.self).split(whereSeparator: \.isNewline) {
            let fields = line.split(separator: " ", omittingEmptySubsequences: true)
            guard fields.count == 2, fields[1] == name else { continue }
            let digest = String(fields[0])
            return HomebrewDesktopUpdate.isSHA256(digest) ? digest : nil
        }
        return nil
    }

    static func sha256(of file: URL) throws -> String {
        let handle = try FileHandle(forReadingFrom: file)
        defer { try? handle.close() }
        var hasher = SHA256()
        while let chunk = try handle.read(upToCount: 1 << 20), !chunk.isEmpty {
            hasher.update(data: chunk)
        }
        return hasher.finalize().map { String(format: "%02x", $0) }.joined()
    }

    private static func expand(_ archive: URL, into folder: URL) async throws {
        let process = Process()
        process.executableURL = URL(fileURLWithPath: "/usr/bin/ditto")
        process.arguments = ["-x", "-k", archive.path, folder.path]
        process.standardInput = FileHandle.nullDevice
        process.standardOutput = FileHandle.nullDevice
        process.standardError = FileHandle.nullDevice
        let status = try await withCheckedThrowingContinuation { (completion: CheckedContinuation<Int32, Error>) in
            process.terminationHandler = { completion.resume(returning: $0.terminationStatus) }
            do {
                try process.run()
            } catch {
                process.terminationHandler = nil
                completion.resume(throwing: error)
            }
        }
        guard status == 0 else { throw UpgradeError.extractionFailed(status) }
    }
}

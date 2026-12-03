import Darwin
import Foundation
import OSLog
import Security

struct HomebrewDesktopInstallation {
    struct Update: Equatable {
        let version: DesktopUpdateVersion
        let bundleURL: URL
        let mayRequireLaunchApproval: Bool

        init(version: DesktopUpdateVersion, bundleURL: URL, mayRequireLaunchApproval: Bool = false) {
            self.version = version
            self.bundleURL = bundleURL
            self.mayRequireLaunchApproval = mayRequireLaunchApproval
        }
    }

    enum UpgradeError: Error {
        case couldNotStart
        case commandFailed(String, Int32)
        case updateNotInstalled
    }

    private struct Receipt: Decodable {
        struct Source: Decodable {
            let tap: String
            let version: String
        }
        let source: Source
    }

    private static let logger = Logger(subsystem: "io.github.yeasy.mdpress.desktop", category: "HomebrewUpdate")
    private let prefix: URL
    private let bundleIdentifier: String
    private let runningBundleURL: URL

    let installedVersion: DesktopUpdateVersion
    var canUpgrade: Bool { FileManager.default.isExecutableFile(atPath: brew.path) }

    init?(bundle: Bundle, prefixes: [URL] = [URL(fileURLWithPath: "/opt/homebrew"), URL(fileURLWithPath: "/usr/local")]) {
        let runningBundleURL = bundle.bundleURL.resolvingSymlinksInPath()
        guard let bundleIdentifier = bundle.bundleIdentifier,
              let value = bundle.object(forInfoDictionaryKey: "CFBundleShortVersionString") as? String,
              let version = DesktopUpdateVersion(value),
              let prefix = prefixes.first(where: { candidate in
                  Self.registeredCask(in: candidate)?.bundleURL.path == runningBundleURL.path
        }) else { return nil }

        self.prefix = prefix
        self.bundleIdentifier = bundleIdentifier
        self.runningBundleURL = runningBundleURL
        installedVersion = version
    }

    func upgrade(toAtLeast minimum: DesktopUpdateVersion) async throws -> Update {
        if let update = installedUpdate(atLeast: minimum) { return update }

        try await run(["update"])
        try await run(["upgrade", "--cask", "--no-quit", "yeasy/tap/mdpress-desktop"])

        guard let update = installedUpdate(atLeast: minimum) else {
            throw UpgradeError.updateNotInstalled
        }
        return update
    }

    private static func registeredCask(in prefix: URL) -> Update? {
        let cask = prefix.appendingPathComponent("Caskroom/mdpress-desktop", isDirectory: true)
        let receiptURL = cask.appendingPathComponent(".metadata/INSTALL_RECEIPT.json")
        guard let data = try? Data(contentsOf: receiptURL), let receipt = try? JSONDecoder().decode(Receipt.self, from: data),
              receipt.source.tap == "yeasy/tap", let version = DesktopUpdateVersion(receipt.source.version) else { return nil }

        // Homebrew leaves a symlink from the staging directory to the app, including with --appdir.
        let staged = cask.appendingPathComponent("\(receipt.source.version)/mdPress.app")
        guard (try? FileManager.default.destinationOfSymbolicLink(atPath: staged.path)) != nil else { return nil }
        return Update(version: version, bundleURL: staged.resolvingSymlinksInPath())
    }

    private func installedUpdate(atLeast minimum: DesktopUpdateVersion) -> Update? {
        guard let update = Self.registeredCask(in: prefix), update.version > installedVersion, update.version >= minimum,
              update.bundleURL.path == runningBundleURL.path else { return nil }

        // The Cask replaces the app at the same path. Bundle can still cache the old Info.plist.
        let contents = update.bundleURL.appendingPathComponent("Contents", isDirectory: true)
        guard let data = try? Data(contentsOf: contents.appendingPathComponent("Info.plist")),
              let info = (try? PropertyListSerialization.propertyList(from: data, format: nil)) as? [String: Any],
              info["CFBundleIdentifier"] as? String == bundleIdentifier,
              let value = info["CFBundleShortVersionString"] as? String, DesktopUpdateVersion(value) == update.version,
              let executableName = info["CFBundleExecutable"] as? String, !executableName.isEmpty,
              !executableName.contains("/"), executableName != ".", executableName != ".." else { return nil }
        let executables = contents.appendingPathComponent("MacOS", isDirectory: true)
        let executable = executables.appendingPathComponent(executableName).resolvingSymlinksInPath()
        guard executable.deletingLastPathComponent().path == executables.path,
              FileManager.default.isExecutableFile(atPath: executable.path) else { return nil }

        return Update(version: update.version, bundleURL: update.bundleURL,
                      mayRequireLaunchApproval: Self.mayRequireLaunchApproval(at: update.bundleURL))
    }

    private static func mayRequireLaunchApproval(at bundleURL: URL) -> Bool {
        let quarantined = bundleURL.path.withCString { getxattr($0, "com.apple.quarantine", nil, 0, 0, 0) > 0 }
        guard quarantined else { return false }

        // A quarantined ad-hoc signature can prompt Gatekeeper when Launch Services opens the update.
        var code: SecStaticCode?
        var signingInfo: CFDictionary?
        guard SecStaticCodeCreateWithPath(bundleURL as CFURL, [], &code) == errSecSuccess, let code,
              SecCodeCopySigningInformation(code, SecCSFlags(rawValue: kSecCSSigningInformation), &signingInfo) == errSecSuccess,
              let flags = (signingInfo as? [String: Any])?[kSecCodeInfoFlags as String] as? NSNumber else { return true }
        return SecCodeSignatureFlags(rawValue: flags.uint32Value).contains(.adhoc)
    }

    private var brew: URL { prefix.appendingPathComponent("bin/brew") }

    private func run(_ arguments: [String]) async throws {
        let process = Process()
        if prefix.path == "/usr/local" {
            // Keep using Intel Homebrew even when Apple Silicon is running the launcher.
            process.executableURL = URL(fileURLWithPath: "/usr/bin/arch")
            process.arguments = ["-x86_64", brew.path] + arguments
        } else {
            process.executableURL = brew
            process.arguments = arguments
        }
        process.currentDirectoryURL = prefix
        var environment = ProcessInfo.processInfo.environment.filter { !$0.key.hasPrefix("GIT_") }
        let inheritedPath = environment["PATH"] ?? "/usr/bin:/bin:/usr/sbin:/sbin"
        environment["PATH"] = "\(prefix.appendingPathComponent("bin").path):\(inheritedPath)"
        environment["NONINTERACTIVE"] = "1"
        environment["GIT_TERMINAL_PROMPT"] = "0"
        environment["GIT_ASKPASS"] = "/usr/bin/false"
        environment["SSH_ASKPASS"] = "/usr/bin/false"
        environment["HOMEBREW_NO_SUDO"] = "1"
        environment["HOMEBREW_NO_AUTO_UPDATE"] = "1"
        process.environment = environment
        process.standardInput = FileHandle.nullDevice
        process.standardOutput = FileHandle.nullDevice
        process.standardError = FileHandle.nullDevice

        let status = try await withCheckedThrowingContinuation { (completion: CheckedContinuation<Int32, Error>) in
            process.terminationHandler = { completion.resume(returning: $0.terminationStatus) }
            do {
                try process.run()
            } catch {
                process.terminationHandler = nil
                Self.logger.error("Could not start Homebrew: \(error.localizedDescription, privacy: .private)")
                completion.resume(throwing: UpgradeError.couldNotStart)
            }
        }
        guard status == 0 else {
            let step = arguments[0]
            Self.logger.error("Homebrew \(step, privacy: .public) exited with status \(status)")
            throw UpgradeError.commandFailed(step, status)
        }
    }
}

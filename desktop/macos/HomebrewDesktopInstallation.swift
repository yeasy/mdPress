import Foundation
import OSLog

struct HomebrewDesktopInstallation {
    struct Update: Equatable {
        let version: DesktopUpdateVersion
        let bundleURL: URL
    }

    enum UpgradeError: Error {
        case couldNotStart
        case commandFailed(String, Int32)
        case updateNotInstalled
    }

    private static let logger = Logger(subsystem: "io.github.yeasy.mdpress.desktop", category: "HomebrewUpdate")
    private let prefix: URL
    private let formulaDirectory: URL
    private let bundleIdentifier: String

    init?(bundleURL: URL) {
        let runningBundle = bundleURL.resolvingSymlinksInPath()
        guard let formulaDirectory = HomebrewDesktopUpdate.managedFormulaDirectory(for: runningBundle),
              let bundleIdentifier = Bundle(url: runningBundle)?.bundleIdentifier else { return nil }

        let cellarParent = formulaDirectory.deletingLastPathComponent().deletingLastPathComponent()
        // Older Intel Homebrew installations can keep the Cellar under /usr/local/Homebrew.
        var prefixes = [cellarParent]
        if cellarParent.lastPathComponent == "Homebrew" {
            prefixes.append(cellarParent.deletingLastPathComponent())
        }
        guard let prefix = prefixes.first(where: { candidate in
            let executable = candidate.appendingPathComponent("bin/brew")
            let active = Self.activeBundle(in: candidate)
            return FileManager.default.isExecutableFile(atPath: executable.path)
                && HomebrewDesktopUpdate.managedFormulaDirectory(for: active)?.path == formulaDirectory.path
        }) else { return nil }

        self.prefix = prefix
        self.formulaDirectory = formulaDirectory
        self.bundleIdentifier = bundleIdentifier
    }

    func upgrade(from installed: DesktopUpdateVersion, toAtLeast minimum: DesktopUpdateVersion) async throws -> Update {
        if let update = installedUpdate(newerThan: installed, atLeast: minimum) { return update }

        try await run(["update"])
        try await run(["upgrade", "--formula", "yeasy/tap/mdpress"])

        guard let update = installedUpdate(newerThan: installed, atLeast: minimum) else {
            throw UpgradeError.updateNotInstalled
        }
        return update
    }

    private static func activeBundle(in prefix: URL) -> URL {
        prefix.appendingPathComponent("opt/mdpress/mdPress.app", isDirectory: true)
    }

    private func installedUpdate(newerThan installed: DesktopUpdateVersion, atLeast minimum: DesktopUpdateVersion) -> Update? {
        let target = Self.activeBundle(in: prefix).resolvingSymlinksInPath()
        guard HomebrewDesktopUpdate.managedFormulaDirectory(for: target)?.path == formulaDirectory.path,
              let bundle = Bundle(url: target), bundle.bundleIdentifier == bundleIdentifier,
              let value = bundle.object(forInfoDictionaryKey: "CFBundleShortVersionString") as? String,
              let version = DesktopUpdateVersion(value), version > installed, version >= minimum,
              let executable = bundle.executableURL?.resolvingSymlinksInPath(),
              executable.deletingLastPathComponent().path == target.appendingPathComponent("Contents/MacOS").path,
              FileManager.default.isExecutableFile(atPath: executable.path) else { return nil }

        return Update(version: version, bundleURL: target)
    }

    private func run(_ arguments: [String]) async throws {
        let process = Process()
        let brew = prefix.appendingPathComponent("bin/brew")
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
        // The next launch uses the new keg; the running app still needs the previous one.
        environment["HOMEBREW_NO_INSTALL_CLEANUP"] = "1"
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

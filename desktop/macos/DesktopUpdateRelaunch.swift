import Darwin
import Foundation

@MainActor
enum DesktopUpdateRelaunch {
    private static var lifetimeWriter: FileHandle?

    static func schedule(for bundleURL: URL) throws {
        guard let executable = Bundle(url: bundleURL)?.executableURL,
              FileManager.default.isExecutableFile(atPath: executable.path) else {
            throw CocoaError(.fileNoSuchFile)
        }
        try schedule(for: bundleURL, openingWith: URL(fileURLWithPath: "/usr/bin/open"))
    }

    static func schedule(for bundleURL: URL, openingWith opener: URL) throws {
        guard lifetimeWriter == nil else { throw POSIXError(.EBUSY) }
        let lifetime = Pipe()
        let writer = lifetime.fileHandleForWriting
        // The helper must only hold the read end, so it sees EOF when this app exits.
        guard fcntl(writer.fileDescriptor, F_SETFD, FD_CLOEXEC) != -1 else {
            throw POSIXError(POSIXErrorCode(rawValue: errno) ?? .EIO)
        }

        let waiter = Process()
        waiter.executableURL = URL(fileURLWithPath: "/bin/bash")
        waiter.currentDirectoryURL = URL(fileURLWithPath: "/", isDirectory: true)
        // Bash reports EOF as 1 and a timeout as a status greater than 128.
        // Use positional parameters so the bundle path is never interpreted as shell code.
        waiter.arguments = ["-p", "-c", """
            IFS= read -r -t 120 unused
            if [[ $? -eq 1 ]]; then
                "$1" -n "$2" || exec "$1" -R "$2"
            fi
            """, "mdpress-relaunch", opener.path, bundleURL.path]
        waiter.standardInput = lifetime
        waiter.standardOutput = FileHandle.nullDevice
        waiter.standardError = FileHandle.nullDevice
        try waiter.run()
        lifetimeWriter = writer
    }
}

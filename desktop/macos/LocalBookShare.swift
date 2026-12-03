import AppKit
import Darwin
import Foundation
import Network
import SystemConfiguration

@MainActor
final class LocalBookShare: ObservableObject {
    struct Visitor: Decodable, Identifiable, Sendable {
        let id: Int
        let joinedAt: TimeInterval
    }

    struct Reading {
        let title: String
        let url: URL
        let expiresAt: Date
        let maxVisitors: Int
        var visitors: [Visitor]
    }

    enum Phase {
        case idle, preparing, reading(Reading), stopping(wasReading: Bool)
    }

    @Published private(set) var phase: Phase = .idle
    @Published private(set) var issue: String?

    var reading: Reading? {
        if case .reading(let reading) = phase { return reading }
        return nil
    }

    var isBusy: Bool { attempt != nil }
    var stoppingShare: Bool {
        if case .stopping(wasReading: true) = phase { return true }
        return false
    }

    private struct Message: Decodable, Sendable {
        enum Kind: String, Decodable, Sendable { case ready, visitors }

        let type: Kind
        let url: URL?
        let expiresAt: TimeInterval?
        let visitors: [Visitor]?
    }

    @MainActor
    private final class Attempt {
        let book: URL
        let title: String
        let maxVisitors: Int
        let duration: Int
        let exporter: DesktopExport
        let monitor = NWPathMonitor()
        var network: ShareNetwork?
        var sleepObserver: (any NSObjectProtocol)?
        var build: Task<Void, Never>?
        var timer: Task<Void, Never>?
        var scratch: URL?
        var child: Process?
        var writer: FileHandle?
        var sendingArchive = false
        var stopping = false

        init(book: URL, title: String, engine: URL, maxVisitors: Int, duration: Int) {
            self.book = book
            self.title = title
            self.maxVisitors = maxVisitors
            self.duration = duration
            exporter = DesktopExport(executable: engine)
        }
    }

    private var attempt: Attempt?

    func start(book: URL, title: String, engine: URL, maxVisitors: Int, duration: Int) {
        guard attempt == nil, (1...20).contains(maxVisitors), (1800...7200).contains(duration) else { return }
        let attempt = Attempt(book: book, title: title, engine: engine, maxVisitors: maxVisitors, duration: duration)
        self.attempt = attempt
        issue = nil
        phase = .preparing
        attempt.monitor.pathUpdateHandler = { [weak self, weak attempt] path in
            DispatchQueue.main.async {
                guard let self, let attempt, self.attempt === attempt, !attempt.stopping else { return }
                self.updateNetwork(path, attempt: attempt)
            }
        }
        attempt.monitor.start(queue: DispatchQueue(label: "org.mdpress.reading-share.network"))
        attempt.sleepObserver = NSWorkspace.shared.notificationCenter.addObserver(
            forName: NSWorkspace.willSleepNotification, object: nil, queue: .main
        ) { [weak self, weak attempt] _ in
            MainActor.assumeIsolated {
                guard let self, let attempt, self.attempt === attempt else { return }
                self.stop(issue: Self.networkChanged)
            }
        }
    }

    func stop() { stop(issue: nil) }

    func clear() {
        guard let attempt else {
            issue = nil
            return
        }
        stop()
        issue = nil
        removeSnapshot(attempt)
    }

    private func updateNetwork(_ path: NWPath, attempt: Attempt) {
        // Even the same local address can belong to a new network after a path change.
        guard attempt.network == nil else {
            stop(issue: Self.networkChanged)
            return
        }
        guard let network = ShareNetwork(path: path) else {
            stop(issue: words("Connect this Mac to a private Wi-Fi or Ethernet network to share the book.",
                              "请将这台 Mac 连接到专用 Wi-Fi 或有线网络，再分享这本书。"))
            return
        }
        attempt.network = network
        attempt.build = Task { [weak self, weak attempt] in
            guard let self, let attempt else { return }
            do {
                let scratch = try DesktopExport.scratchFolder()
                attempt.scratch = scratch
                let archive = scratch.appendingPathComponent("book.zip")
                try await attempt.exporter.makeSharingSnapshot(book: attempt.book, at: archive)
                guard self.attempt === attempt, !attempt.stopping, !Task.isCancelled else { return }
                attempt.build = nil
                guard ShareNetwork(path: attempt.monitor.currentPath) == network else {
                    self.stop(issue: Self.networkChanged)
                    return
                }
                try self.launch(attempt, network: network, archive: archive)
            } catch DesktopError.multilingualManuscript {
                guard self.attempt === attempt else { return }
                self.stop(issue: words("Open a specific language edition to share this book.", "请先打开这本书的单个语言版本。"))
            } catch {
                guard self.attempt === attempt else { return }
                self.stop(issue: Self.startFailure)
            }
        }
    }

    private func launch(_ attempt: Attempt, network: ShareNetwork, archive: URL) throws {
        let values = try archive.resourceValues(forKeys: [.isRegularFileKey, .isSymbolicLinkKey, .fileSizeKey])
        guard values.isRegularFile == true, values.isSymbolicLink == false, let size = values.fileSize, size > 0 else {
            throw CocoaError(.fileReadUnknown)
        }
        guard size <= 64 * 1024 * 1024 else {
            stop(issue: words("The reading copy is larger than 64 MB.", "阅读副本超过 64 MB。"))
            return
        }

        let input = Pipe()
        let output = Pipe()
        let writer = input.fileHandleForWriting
        // Only the app holds the writer after launch. The helper exits when the pipe reaches EOF.
        guard fcntl(writer.fileDescriptor, F_SETFD, FD_CLOEXEC) != -1,
              fcntl(writer.fileDescriptor, F_SETNOSIGPIPE, 1) != -1 else {
            throw POSIXError(.EIO)
        }

        let child = Process()
        child.executableURL = Bundle.main.bundleURL
            .appendingPathComponent("Contents/Helpers/ReadingShare.app/Contents/MacOS/mdpress-share-server")
        child.currentDirectoryURL = URL(fileURLWithPath: "/", isDirectory: true)
        child.arguments = ["--bind", "\(network.address)/\(network.prefix)", "--max-visitors", String(attempt.maxVisitors),
                           "--duration-seconds", String(attempt.duration)]
        child.environment = [:]
        child.standardInput = input
        child.standardOutput = output
        child.standardError = FileHandle.nullDevice
        child.terminationHandler = { [weak self, weak attempt] process in
            let status = process.terminationStatus
            DispatchQueue.main.async {
                guard let self, let attempt, self.attempt === attempt else { return }
                if !attempt.stopping {
                    if self.reading == nil { self.issue = Self.startFailure }
                    else if status != 0 {
                        self.issue = words("The reading share stopped unexpectedly.", "阅读分享意外停止。")
                    }
                }
                self.finish(attempt)
            }
        }
        try child.run()
        attempt.child = child
        attempt.writer = writer
        attempt.sendingArchive = true

        let reader = output.fileHandleForReading
        DispatchQueue.global(qos: .utility).async { [weak self, weak attempt] in
            do {
                try Self.receive(from: reader) { message in
                    DispatchQueue.main.async {
                        guard let self, let attempt, self.attempt === attempt, !attempt.stopping else { return }
                        self.receive(message, attempt: attempt, network: network)
                    }
                }
            } catch {
                DispatchQueue.main.async {
                    guard let self, let attempt, self.attempt === attempt, !attempt.stopping else { return }
                    self.stop(issue: Self.startFailure)
                }
            }
        }

        DispatchQueue.global(qos: .utility).async { [weak self, weak attempt] in
            let sent = (try? Self.sendArchive(archive, size: size, to: writer)) != nil
            DispatchQueue.main.async {
                guard let self, let attempt, self.attempt === attempt else {
                    try? writer.close()
                    return
                }
                attempt.sendingArchive = false
                self.removeSnapshot(attempt)
                if attempt.stopping { try? writer.close() }
                else if !sent { self.stop(issue: Self.startFailure) }
            }
        }

        attempt.timer = Task { [weak self, weak attempt] in
            try? await Task.sleep(for: .seconds(60))
            guard !Task.isCancelled, let self, let attempt, self.attempt === attempt else { return }
            self.stop(issue: Self.startFailure)
        }
    }

    private nonisolated static func sendArchive(_ archive: URL, size: Int, to writer: FileHandle) throws {
        let archive = try FileHandle(forReadingFrom: archive)
        defer { try? archive.close() }
        var length = UInt64(size).bigEndian
        try writer.write(contentsOf: withUnsafeBytes(of: &length) { Data($0) })
        var remaining = size
        while remaining > 0 {
            guard let bytes = try archive.read(upToCount: min(remaining, 64 * 1024)), !bytes.isEmpty else {
                throw CocoaError(.fileReadCorruptFile)
            }
            try writer.write(contentsOf: bytes)
            remaining -= bytes.count
        }
    }

    private nonisolated static func receive(from reader: FileHandle, message: (Message) -> Void) throws {
        defer { try? reader.close() }
        let decoder = JSONDecoder()
        var buffer = Data()
        var chunk = [UInt8](repeating: 0, count: 4096)
        while true {
            let count = chunk.withUnsafeMutableBytes { Darwin.read(reader.fileDescriptor, $0.baseAddress, $0.count) }
            if count == 0 { break }
            if count == -1 {
                if errno == EINTR { continue }
                throw POSIXError(POSIXErrorCode(rawValue: errno) ?? .EIO)
            }
            buffer.append(contentsOf: chunk.prefix(count))
            while let newline = buffer.firstIndex(of: 10) {
                let line = buffer[..<newline]
                guard line.count <= 16_384 else { throw CocoaError(.fileReadCorruptFile) }
                message(try decoder.decode(Message.self, from: line))
                buffer.removeSubrange(...newline)
            }
            guard buffer.count <= 16_384 else { throw CocoaError(.fileReadCorruptFile) }
        }
        if !buffer.isEmpty { throw CocoaError(.fileReadCorruptFile) }
    }

    private func receive(_ message: Message, attempt: Attempt, network: ShareNetwork) {
        switch message.type {
        case .ready:
            guard case .preparing = phase, let url = message.url, let expiresAt = message.expiresAt,
                  let components = URLComponents(url: url, resolvingAgainstBaseURL: false),
                  components.scheme == "http", components.host == network.address,
                  let port = components.port, (1...65_535).contains(port),
                  components.user == nil, components.password == nil, components.query == nil,
                  components.path.hasPrefix("/s/"), components.path.hasSuffix("/"),
                  components.fragment?.hasPrefix("invite=") == true else {
                stop(issue: Self.startFailure)
                return
            }
            guard ShareNetwork(path: attempt.monitor.currentPath) == network else {
                stop(issue: Self.networkChanged)
                return
            }
            attempt.timer?.cancel()
            let expires = Date(timeIntervalSince1970: expiresAt)
            guard expires > .now else {
                stop()
                return
            }
            phase = .reading(Reading(title: attempt.title, url: url, expiresAt: expires,
                                     maxVisitors: attempt.maxVisitors, visitors: []))
        case .visitors:
            guard var reading else { return }
            let visitors = message.visitors ?? []
            guard visitors.count <= reading.maxVisitors else {
                stop(issue: Self.startFailure)
                return
            }
            reading.visitors = visitors
            phase = .reading(reading)
        }
    }

    private func stop(issue: String?) {
        guard let attempt, !attempt.stopping else { return }
        attempt.stopping = true
        self.issue = issue
        phase = .stopping(wasReading: reading != nil)
        attempt.build?.cancel()
        attempt.exporter.cancel()
        attempt.timer?.cancel()
        guard let child = attempt.child else {
            finish(attempt)
            return
        }

        if attempt.sendingArchive {
            // Let a transfer that's in a blocking write drain when the child closes its input.
            if child.isRunning { child.terminate() }
        } else {
            try? attempt.writer?.close()
        }
        attempt.timer = Task { [weak child] in
            try? await Task.sleep(for: .seconds(1))
            guard !Task.isCancelled, let child, child.isRunning else { return }
            child.terminate()
        }
    }

    private func finish(_ attempt: Attempt) {
        attempt.monitor.cancel()
        if let observer = attempt.sleepObserver { NSWorkspace.shared.notificationCenter.removeObserver(observer) }
        attempt.timer?.cancel()
        if !attempt.sendingArchive { try? attempt.writer?.close() }
        removeSnapshot(attempt)
        self.attempt = nil
        phase = .idle
    }

    private func removeSnapshot(_ attempt: Attempt) {
        guard let scratch = attempt.scratch else { return }
        try? FileManager.default.removeItem(at: scratch)
        attempt.scratch = nil
    }

    private static var networkChanged: String {
        words("Sharing ended because the network changed.", "网络已变化，阅读分享已停止。")
    }

    private static var startFailure: String {
        words("Couldn’t start the reading share. Check local network access and try again.",
              "未能启动阅读分享。请检查局域网访问设置后重试。")
    }
}

private struct ShareNetwork: Equatable, Sendable {
    let interface: String
    let address: String
    let prefix: Int
    let router: String?

    init?(path: NWPath) {
        guard path.status == .satisfied, path.supportsIPv4, !path.usesInterfaceType(.other),
              let network = SCDynamicStoreCopyValue(nil, "State:/Network/Global/IPv4" as CFString) as? [String: Any],
              let interface = network[kSCDynamicStorePropNetPrimaryInterface as String] as? String,
              interface.hasPrefix("en"), interface.count > 2, interface.dropFirst(2).allSatisfy(\.isNumber),
              let service = network[kSCDynamicStorePropNetPrimaryService as String] as? String,
              let interfaceType = path.availableInterfaces.first(where: { $0.name == interface })?.type,
              interfaceType == .wifi || interfaceType == .wiredEthernet, path.usesInterfaceType(interfaceType),
              let settings = SCDynamicStoreCopyValue(nil, "State:/Network/Service/\(service)/IPv4" as CFString) as? [String: Any],
              let configuredAddresses = settings[kSCPropNetIPv4Addresses as String] as? [String],
              let address = configuredAddresses.first, let entry = Self.interfaceAddress(interface, matching: address) else { return nil }
        self.interface = interface
        self.address = address
        prefix = entry
        router = network[kSCPropNetIPv4Router as String] as? String
    }

    private static func interfaceAddress(_ interface: String, matching address: String) -> Int? {
        var expected = in_addr()
        guard inet_pton(AF_INET, address, &expected) == 1 else { return nil }
        let ip = UInt32(bigEndian: expected.s_addr)
        guard ip >> 24 == 10 || ip >> 20 == 0xAC1 || ip >> 16 == 0xC0A8 else { return nil }

        var all: UnsafeMutablePointer<ifaddrs>?
        guard getifaddrs(&all) == 0, let all else { return nil }
        defer { freeifaddrs(all) }
        for entry in sequence(first: all, next: { $0.pointee.ifa_next }) {
            let data = entry.pointee
            let requiredFlags = UInt32(IFF_UP | IFF_RUNNING)
            guard String(cString: data.ifa_name) == interface, data.ifa_flags & requiredFlags == requiredFlags,
                  let socket = data.ifa_addr, socket.pointee.sa_family == AF_INET,
                  let mask = data.ifa_netmask, mask.pointee.sa_family == AF_INET else { continue }
            let actual = UnsafeRawPointer(socket).assumingMemoryBound(to: sockaddr_in.self).pointee.sin_addr.s_addr
            guard actual == expected.s_addr else { continue }
            let netmask = UInt32(bigEndian: UnsafeRawPointer(mask)
                .assumingMemoryBound(to: sockaddr_in.self).pointee.sin_addr.s_addr)
            let prefix = netmask.nonzeroBitCount
            guard (8...32).contains(prefix), netmask == UInt32.max << (32 - prefix) else { return nil }
            return prefix
        }
        return nil
    }
}

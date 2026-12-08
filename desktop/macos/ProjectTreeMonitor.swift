import CoreServices
import Darwin
import Foundation

/// Watches an open book's folder for changes made outside mdPress: chapters
/// added, removed or renamed, folders moved, and edits to SUMMARY.md, book.yaml
/// or any other Markdown file. Hidden folders (.git, .obsidian, …) and the
/// folders the project tree leaves out are ignored, and so are mdPress's own
/// saves, which the reader acknowledges with the revision it wrote.
@MainActor
final class ProjectTreeMonitor {
    struct Change: Equatable, Sendable {
        /// Paths relative to the book folder, with "/" separators.
        var paths: Set<String> = []
        /// A file or folder appeared or disappeared, so the folder's listing is out of date.
        var structural = false
    }

    /// Holds the monitor weakly for the event stream, which can deliver one
    /// last batch after the monitor stops.
    private final class Relay: @unchecked Sendable {
        weak var monitor: ProjectTreeMonitor?
    }

    typealias PathFilter = @Sendable (_ relativePath: String, _ isDirectory: Bool) -> Bool

    private(set) var root: URL?
    private var rootPrefixes: [String] = []
    private var stream: FSEventStreamRef?
    private var isKnown: (String) -> Bool = { _ in false }
    private var pathFilter: PathFilter?
    private var onChange: ((Change) -> Void)?
    private var acknowledged: [String: ReaderSourceMonitor.Revision] = [:]
    private var pending: [String: FSEventStreamEventFlags] = [:]
    private var needsFullRescan = false
    private var pendingDelivery: Task<Void, Never>?

    deinit {
        if let stream {
            FSEventStreamStop(stream)
            FSEventStreamInvalidate(stream)
            FSEventStreamRelease(stream)
        }
        pendingDelivery?.cancel()
    }

    /// Starts watching `root`, or stops when it is nil. `isKnown` says whether
    /// the folder listing the reader shows has an item at a relative path.
    /// `filter`, when given, replaces the default book-file filter.
    func setRoot(_ root: URL?, filter: PathFilter? = nil,
                 isKnown: @escaping (String) -> Bool = { _ in false },
                 onChange: @escaping (Change) -> Void = { _ in }) {
        let root = root?.standardizedFileURL
        self.isKnown = isKnown
        self.pathFilter = filter
        self.onChange = onChange
        guard root != self.root else { return }
        stop()
        self.root = root
        guard let root else { return }
        var prefixes = [root.path]
        if let real = realpath(root.path, nil) {
            prefixes.append(String(cString: real))
            free(real)
        }
        rootPrefixes = Array(Set(prefixes.map { $0.hasSuffix("/") ? $0 : $0 + "/" }))
        start(root)
    }

    /// Records a revision mdPress wrote itself, so its own save is not
    /// reported as a change from outside.
    func acknowledge(_ url: URL, revision: ReaderSourceMonitor.Revision?) {
        guard let revision, let relative = relativePath(url.standardizedFileURL.path) else { return }
        acknowledged[relative] = revision
    }

    private func start(_ root: URL) {
        let relay = Relay()
        relay.monitor = self
        var context = FSEventStreamContext(
            version: 0, info: Unmanaged.passRetained(relay).toOpaque(), retain: nil,
            release: { info in
                guard let info else { return }
                Unmanaged<Relay>.fromOpaque(info).release()
            },
            copyDescription: nil)
        let callback: FSEventStreamCallback = { _, info, count, paths, flags, _ in
            guard let info else { return }
            let relay = Unmanaged<Relay>.fromOpaque(info).takeUnretainedValue()
            let paths = unsafeBitCast(paths, to: NSArray.self) as? [String] ?? []
            let flags = Array(UnsafeBufferPointer(start: flags, count: count))
            MainActor.assumeIsolated { relay.monitor?.receive(paths, flags) }
        }
        let options = FSEventStreamCreateFlags(kFSEventStreamCreateFlagFileEvents | kFSEventStreamCreateFlagUseCFTypes |
                                               kFSEventStreamCreateFlagWatchRoot)
        guard let stream = FSEventStreamCreate(nil, callback, &context, [root.path] as CFArray,
                                               FSEventStreamEventId(kFSEventStreamEventIdSinceNow), 0.2, options) else {
            return
        }
        FSEventStreamSetDispatchQueue(stream, .main)
        guard FSEventStreamStart(stream) else {
            FSEventStreamInvalidate(stream)
            FSEventStreamRelease(stream)
            return
        }
        self.stream = stream
    }

    private func stop() {
        if let stream {
            FSEventStreamStop(stream)
            FSEventStreamInvalidate(stream)
            FSEventStreamRelease(stream)
        }
        stream = nil
        root = nil
        rootPrefixes = []
        acknowledged = [:]
        pending = [:]
        needsFullRescan = false
        pendingDelivery?.cancel()
        pendingDelivery = nil
    }

    private func receive(_ paths: [String], _ flags: [FSEventStreamEventFlags]) {
        guard root != nil else { return }
        let rescan = FSEventStreamEventFlags(kFSEventStreamEventFlagMustScanSubDirs | kFSEventStreamEventFlagUserDropped |
                                             kFSEventStreamEventFlagKernelDropped | kFSEventStreamEventFlagRootChanged)
        for (path, flag) in zip(paths, flags) {
            if flag & rescan != 0 {
                needsFullRescan = true
                continue
            }
            guard let relative = relativePath(path) else { continue }
            pending[relative, default: 0] |= flag
        }
        guard pendingDelivery == nil, needsFullRescan || !pending.isEmpty else { return }
        // A rename arrives as two events, often in separate batches.
        pendingDelivery = Task { [weak self] in
            do { try await Task.sleep(for: .milliseconds(150)) }
            catch { return }
            self?.deliver()
        }
    }

    private func deliver() {
        pendingDelivery = nil
        guard let root else { return }
        var change = Change(structural: needsFullRescan)
        let isDirectory = FSEventStreamEventFlags(kFSEventStreamEventFlagItemIsDir)
        let moved = FSEventStreamEventFlags(kFSEventStreamEventFlagItemCreated | kFSEventStreamEventFlagItemRemoved |
                                            kFSEventStreamEventFlagItemRenamed)
        for (relative, flags) in pending {
            let directory = flags & isDirectory != 0
            let watched = pathFilter?(relative, directory) ?? Self.isWatched(relative, isDirectory: directory)
            guard watched else { continue }
            // A folder's own attributes changing says nothing about the book.
            if directory && flags & moved == 0 { continue }
            let url = root.appendingPathComponent(relative)
            let exists = FileManager.default.fileExists(atPath: url.path)
            if !directory, exists, let saved = acknowledged[relative],
               ReaderSourceMonitor.Revision.read(at: url) == saved { continue }
            change.paths.insert(relative)
            if exists != isKnown(relative) { change.structural = true }
        }
        pending = [:]
        needsFullRescan = false
        if change.structural || !change.paths.isEmpty { onChange?(change) }
    }

    private func relativePath(_ path: String) -> String? {
        for prefix in rootPrefixes where path.hasPrefix(prefix) {
            var relative = String(path.dropFirst(prefix.count))
            while relative.hasSuffix("/") { relative.removeLast() }
            return relative.isEmpty ? nil : relative
        }
        return nil
    }

    /// Whether a change at a relative path can change the book: Markdown
    /// files, the book's configuration, and folders, outside hidden and
    /// excluded folders.
    nonisolated static func isWatched(_ relative: String, isDirectory: Bool) -> Bool {
        let parts = relative.split(separator: "/").map(String.init)
        guard let name = parts.last else { return false }
        for part in parts where part.hasPrefix(".") || FolderProjectSnapshot.excludedDirectories.contains(part) {
            return false
        }
        if isDirectory { return true }
        let suffix = (name as NSString).pathExtension.lowercased()
        return suffix == "md" || suffix == "markdown" || FolderProjectSnapshot.bookSourceNames.contains(name)
    }
}

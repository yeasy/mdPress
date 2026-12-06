import Darwin
import Foundation

/// Watches the current source path for both writes and atomic file replacement.
@MainActor
final class ReaderSourceMonitor {
    struct Revision: Equatable, Sendable {
        fileprivate let identity: Identity
        let byteCount: Int64
        private let modifiedSeconds: Int
        private let modifiedNanoseconds: Int
        private let changedSeconds: Int
        private let changedNanoseconds: Int

        /// Whether both revisions are of the same file on disk, even under
        /// another name after a move.
        func isSameFile(as other: Revision) -> Bool { identity == other.identity }

        static func read(at url: URL) -> Revision? {
            guard let info = fileInfo(at: url), info.st_mode & S_IFMT == S_IFREG else { return nil }
            return Revision(identity: Identity(info), byteCount: info.st_size,
                            modifiedSeconds: info.st_mtimespec.tv_sec, modifiedNanoseconds: info.st_mtimespec.tv_nsec,
                            changedSeconds: info.st_ctimespec.tv_sec, changedNanoseconds: info.st_ctimespec.tv_nsec)
        }
    }

    fileprivate struct Identity: Equatable, Sendable {
        let device: dev_t
        let inode: ino_t

        init(_ info: stat) {
            device = info.st_dev
            inode = info.st_ino
        }
    }

    @MainActor
    private final class Watch {
        let url: URL
        let identity: Identity
        private(set) var needsReplacement = false
        private let source: any DispatchSourceFileSystemObject

        init?(url: URL, onEvent: @escaping @MainActor () -> Void) {
            let descriptor = open(url.path, O_EVTONLY | O_CLOEXEC)
            guard descriptor >= 0 else { return nil }
            var info = stat()
            guard fstat(descriptor, &info) == 0 else {
                close(descriptor)
                return nil
            }
            self.url = url
            identity = Identity(info)
            source = DispatchSource.makeFileSystemObjectSource(
                fileDescriptor: descriptor, eventMask: [.write, .extend, .attrib, .rename, .delete, .revoke],
                queue: .main
            )
            source.setEventHandler { [weak self] in
                MainActor.assumeIsolated {
                    guard let self else { return }
                    if !self.source.data.intersection([.rename, .delete, .revoke]).isEmpty {
                        self.needsReplacement = true
                    }
                    onEvent()
                }
            }
            source.setCancelHandler { close(descriptor) }
            source.activate()
        }

        deinit { source.cancel() }
    }

    private(set) var source: URL?
    private var lastRevision: Revision?
    private var fileWatch: Watch?
    private var directoryWatch: Watch?
    private var onExternalChange: ((URL, Revision?) -> Void)?
    private var pendingCheck: Task<Void, Never>?

    deinit { pendingCheck?.cancel() }

    func setSource(_ url: URL?, onExternalChange: @escaping (URL, Revision?) -> Void) {
        let url = url?.standardizedFileURL
        self.onExternalChange = url == nil ? nil : onExternalChange
        guard source != url else { return }
        pendingCheck?.cancel()
        pendingCheck = nil
        fileWatch = nil
        directoryWatch = nil
        source = url
        lastRevision = url.flatMap(Revision.read(at:))
        checkForChanges()
    }

    /// Records a revision returned by our successful write. If another writer has
    /// already replaced it, the next check still observes that difference.
    func acknowledge(_ revision: Revision?, for url: URL) {
        guard let revision, source == url.standardizedFileURL else { return }
        lastRevision = revision
    }

    func acknowledgeCurrentRevision(for url: URL) {
        guard source == url.standardizedFileURL else { return }
        lastRevision = Revision.read(at: url)
    }

    func checkForChanges() {
        pendingCheck?.cancel()
        pendingCheck = nil
        guard let source else { return }
        let observed = refreshWatches(for: source)
        guard lastRevision != observed else { return }
        lastRevision = observed
        onExternalChange?(source, observed)
    }

    private func scheduleCheck() {
        guard pendingCheck == nil else { return }
        pendingCheck = Task { [weak self] in
            do { try await Task.sleep(for: .milliseconds(120)) }
            catch { return }
            self?.checkForChanges()
        }
    }

    private func refreshWatches(for source: URL) -> Revision? {
        let event: @MainActor () -> Void = { [weak self] in self?.scheduleCheck() }
        if let parent = Self.nearestDirectory(to: source) {
            if directoryWatch?.url != parent.url || directoryWatch?.identity != parent.identity ||
                directoryWatch?.needsReplacement == true {
                directoryWatch = Watch(url: parent.url, onEvent: event)
            }
        } else {
            directoryWatch = nil
        }

        let revision = Revision.read(at: source)
        if let revision {
            if fileWatch?.identity != revision.identity || fileWatch?.needsReplacement == true {
                fileWatch = Watch(url: source, onEvent: event)
            }
        } else {
            fileWatch = nil
        }
        return revision
    }

    private static func nearestDirectory(to source: URL) -> (url: URL, identity: Identity)? {
        var directory = source.deletingLastPathComponent()
        while true {
            if let info = fileInfo(at: directory), info.st_mode & S_IFMT == S_IFDIR {
                return (directory, Identity(info))
            }
            let parent = directory.deletingLastPathComponent()
            guard directory != parent else { return nil }
            directory = parent
        }
    }
}

private func fileInfo(at url: URL) -> stat? {
    var info = stat()
    return stat(url.path, &info) == 0 ? info : nil
}

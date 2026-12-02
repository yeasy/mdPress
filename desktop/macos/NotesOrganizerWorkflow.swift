import CryptoKit
import Darwin
import Foundation

struct NotesOrganizerWorkflow: Codable, Sendable {
    enum Method: String, CaseIterable, Codable, Sendable {
        case duplicates, topics
    }

    struct Batch: Codable, Sendable {
        let revisions: [String: Data]
        var proposals: [NotesOrganizer.Proposal]?
        var drafts: [UUID: String] = [:]
        var failures: [UUID: String] = [:]
    }

    let id: UUID
    let method: Method
    let batches: [[String]]
    private(set) var index = 0
    fileprivate var revision = 0
    var checkpoint: Batch?

    init(files: Set<String>, method: Method) {
        id = UUID()
        self.method = method
        let ordered = files.sorted()
        let size = NotesOrganizer.maximumSelection
        var batches = stride(from: 0, to: ordered.count, by: size).map { start in
            Array(ordered[start..<min(start + size, ordered.count)])
        }
        if batches.count > 1, batches.last?.count == 1 {
            let previous = batches.count - 2
            let file = batches[previous].removeLast()
            batches[previous + 1].insert(file, at: 0)
        }
        self.batches = batches
    }

    var currentFiles: [String]? { batches.indices.contains(index) ? batches[index] : nil }

    mutating func advance() {
        guard currentFiles != nil else { return }
        index += 1
        checkpoint = nil
    }

    func prepare(in snapshot: FolderProjectSnapshot) throws -> NotesOrganizer.Request {
        guard let currentFiles else { throw NotesOrganizer.Issue.invalidSelection }
        let request = try NotesOrganizer.prepare(in: snapshot, selected: Set(currentFiles))
        if let revisions = checkpoint?.revisions, revisions != request.revisions {
            let changed = Set(revisions.keys).union(request.revisions.keys).sorted().first {
                revisions[$0] != request.revisions[$0]
            }
            throw NotesOrganizer.Issue.sourceChanged(changed ?? snapshot.root.path)
        }
        return request
    }
}

struct NotesOrganizerJournal: Sendable {
    struct Entry: Codable, Identifiable, Sendable {
        let workflowID: UUID
        let batchIndex: Int
        let date: Date
        let receipt: NotesOrganizer.Receipt
        let skippedGroups: [String]
        let ungroupedFiles: [String]
        var committed = false
        var undone = false
        var id: UUID { receipt.id }
    }

    struct Progress: Sendable {
        var workflow: NotesOrganizerWorkflow?
        let history: [Entry]
    }

    private let root: URL
    private let identity: NotesOrganizerFiles.Identity
    private let directory: URL
    private var activeURL: URL { directory.appendingPathComponent("active.plist") }

    init(root: URL, storage: URL? = nil) throws {
        self.root = root
        identity = try NotesOrganizerFiles(at: root).identity
        let base = storage ?? URL.applicationSupportDirectory
            .appendingPathComponent(Bundle.main.bundleIdentifier ?? "io.github.yeasy.mdpress.desktop", isDirectory: true)
            .appendingPathComponent("Note Organization", isDirectory: true)
        let key = "\(root.path)\u{0}\(identity.device)\u{0}\(identity.inode)"
        let digest = SHA256.hash(data: Data(key.utf8)).map { String(format: "%02x", $0) }.joined()
        directory = base.appendingPathComponent(digest, isDirectory: true)
    }

    func load() throws -> Progress {
        try locked {
            let history = try readHistory()
            let workflow = recover(try read(NotesOrganizerWorkflow.self, at: activeURL), history: history)
            return Progress(workflow: workflow, history: history)
        }
    }

    func save(_ workflow: NotesOrganizerWorkflow) throws -> NotesOrganizerWorkflow {
        try locked {
            let saved = try read(NotesOrganizerWorkflow.self, at: activeURL)
            if workflow.revision == 0 {
                guard try recover(saved, history: readHistory()) == nil else { throw NotesOrganizer.Issue.workflowChanged }
            } else {
                guard saved?.id == workflow.id, saved?.revision == workflow.revision else {
                    throw NotesOrganizer.Issue.workflowChanged
                }
            }
            var next = workflow
            next.revision += 1
            try write(next, to: activeURL)
            return next
        }
    }

    func discard(_ workflow: NotesOrganizerWorkflow) throws {
        try locked {
            let saved = try read(NotesOrganizerWorkflow.self, at: activeURL)
            guard saved?.id == workflow.id, saved?.revision == workflow.revision else {
                throw NotesOrganizer.Issue.workflowChanged
            }
            try FileManager.default.removeItem(at: activeURL)
        }
    }

    func apply(_ plan: NotesOrganizer.Plan, selected: Set<UUID>, workflow: NotesOrganizerWorkflow,
               ungroupedFiles: [String]) throws -> Entry {
        try locked {
            guard plan.root == root, let current = try read(NotesOrganizerWorkflow.self, at: activeURL),
                  current.id == workflow.id, current.index == workflow.index,
                  current.revision == workflow.revision else {
                throw NotesOrganizer.Issue.workflowChanged
            }
            let url = recordURL(workflowID: workflow.id, index: workflow.index)
            if let existing = try read(Entry.self, at: url),
               existing.committed || NotesOrganizer.isInstalled(existing.receipt) {
                throw NotesOrganizer.Issue.outputExists(existing.receipt.files.first ?? root.path)
            }
            let date = Date()
            let skipped = (current.checkpoint?.proposals ?? []).filter { !selected.contains($0.id) }.map(\.title)
            let receipt = try NotesOrganizer.apply(plan, selected: selected) { receipt in
                let entry = Entry(workflowID: workflow.id, batchIndex: workflow.index, date: date, receipt: receipt,
                                  skippedGroups: skipped, ungroupedFiles: ungroupedFiles)
                try write(entry, to: url)
            }
            let applied = Entry(workflowID: workflow.id, batchIndex: workflow.index, date: date, receipt: receipt,
                                skippedGroups: skipped, ungroupedFiles: ungroupedFiles, committed: true)
            // The pending record and the batch marker recover a commit if the app exits here.
            try? write(applied, to: url)
            return applied
        }
    }

    private func recover(_ saved: NotesOrganizerWorkflow?, history: [Entry]) -> NotesOrganizerWorkflow? {
        guard var saved else { return nil }
        let finished = Set(history.lazy.filter { $0.workflowID == saved.id }.map(\.batchIndex))
        while saved.currentFiles != nil, finished.contains(saved.index) { saved.advance() }
        return saved.currentFiles == nil ? nil : saved
    }

    func undo(_ entry: Entry) throws -> Entry {
        try locked {
            let url = recordURL(workflowID: entry.workflowID, index: entry.batchIndex)
            guard var saved = try read(Entry.self, at: url), saved.id == entry.id, !saved.undone,
                  saved.receipt.root == root else { throw NotesOrganizer.Issue.invalidSelection }
            try NotesOrganizer.undo(saved.receipt)
            saved.undone = true
            saved.committed = true
            try write(saved, to: url)
            return saved
        }
    }

    private func readHistory() throws -> [Entry] {
        let files = try FileManager.default.contentsOfDirectory(at: directory, includingPropertiesForKeys: nil)
        return try files.filter { $0.lastPathComponent.hasPrefix("batch-") && $0.pathExtension == "plist" }
            .compactMap { try read(Entry.self, at: $0) }
            .filter { $0.receipt.root == root && ($0.committed || NotesOrganizer.isInstalled($0.receipt)) }
            .sorted { $0.date > $1.date }
    }

    private func recordURL(workflowID: UUID, index: Int) -> URL {
        directory.appendingPathComponent("batch-\(workflowID.uuidString)-\(index).plist")
    }

    private func read<Value: Decodable>(_ type: Value.Type, at url: URL) throws -> Value? {
        do {
            return try PropertyListDecoder().decode(type, from: Data(contentsOf: url))
        } catch let error as CocoaError where error.code == .fileReadNoSuchFile {
            return nil
        }
    }

    private func write<Value: Encodable>(_ value: Value, to url: URL) throws {
        let encoder = PropertyListEncoder()
        encoder.outputFormat = .binary
        try encoder.encode(value).write(to: url, options: .atomic)
    }

    private func locked<Result>(_ work: () throws -> Result) throws -> Result {
        guard try NotesOrganizerFiles(at: root).identity == identity else {
            throw NotesOrganizer.Issue.sourceChanged(root.path)
        }
        try FileManager.default.createDirectory(at: directory, withIntermediateDirectories: true,
                                                attributes: [.posixPermissions: 0o700])
        let lock = directory.appendingPathComponent(".lock")
        let fd = open(lock.path, O_WRONLY | O_CREAT | O_CLOEXEC | O_NOFOLLOW, 0o600)
        guard fd >= 0 else { throw POSIXError(POSIXErrorCode(rawValue: errno) ?? .EIO) }
        defer { close(fd) }
        while flock(fd, LOCK_EX) != 0 {
            if errno != EINTR { throw POSIXError(POSIXErrorCode(rawValue: errno) ?? .EIO) }
        }
        return try work()
    }
}

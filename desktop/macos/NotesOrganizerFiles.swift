import Darwin
import Foundation

/// Operations stay relative to an open project directory and publish a completed batch in one rename.
final class NotesOrganizerFiles {
    struct Identity: Equatable, Sendable {
        let device: dev_t
        let inode: ino_t
    }

    static let markerName = ".mdpress-organized"
    private static let marker = Data("mdPress note organizer batch\n".utf8)
    private static let outputName = "Organized Notes"
    private let project: Int32
    let identity: Identity

    init(at root: URL) throws {
        guard let resolved = realpath(root.path, nil) else { throw Self.systemError() }
        defer { free(resolved) }
        let path = String(cString: resolved)
        // Foundation shortens macOS aliases such as /private/var to /var.
        guard URL(fileURLWithPath: path).standardizedFileURL.path == root.path else {
            throw CocoaError(.fileReadInvalidFileName)
        }
        let flags = O_RDONLY | O_DIRECTORY | O_NOFOLLOW | O_CLOEXEC
        var descriptor = open("/", flags)
        guard descriptor >= 0 else { throw Self.systemError() }
        do {
            for component in path.split(separator: "/") {
                let child = openat(descriptor, String(component), flags)
                guard child >= 0 else { throw Self.systemError() }
                close(descriptor)
                descriptor = child
            }
            identity = try Self.identity(of: descriptor)
            project = descriptor
        } catch {
            close(descriptor)
            throw error
        }
    }

    deinit { close(project) }

    static func isOutputName(_ name: String) -> Bool {
        if name == outputName { return true }
        let prefix = outputName + " "
        return name.hasPrefix(prefix) && Int(name.dropFirst(prefix.count)) != nil
    }

    func availableDestination() throws -> String {
        for number in 1...999 {
            let name = number == 1 ? Self.outputName : "\(Self.outputName) \(number)"
            var information = stat()
            if fstatat(project, name, &information, AT_SYMLINK_NOFOLLOW) == 0 { continue }
            if errno == ENOENT { return name }
            throw Self.systemError()
        }
        throw NotesOrganizer.Issue.outputExists(Self.outputName)
    }

    func read(_ path: String, limit: Int) throws -> Data {
        try Self.read(path, from: project, limit: limit)
    }

    func install(_ documents: [String: Data], as directory: String, verifySources: () throws -> Void) throws -> Identity {
        let staged = ".mdpress-organize-" + UUID().uuidString
        guard mkdirat(project, staged, 0o755) == 0 else { throw Self.systemError() }
        let descriptor = openat(project, staged, O_RDONLY | O_DIRECTORY | O_NOFOLLOW | O_CLOEXEC)
        guard descriptor >= 0 else {
            let error = Self.systemError()
            unlinkat(project, staged, AT_REMOVEDIR)
            throw error
        }
        var committed = false
        var written: [String] = []
        defer {
            if !committed {
                for file in written { unlinkat(descriptor, file, 0) }
                unlinkat(project, staged, AT_REMOVEDIR)
            }
            close(descriptor)
        }

        let outputs = documents.merging([Self.markerName: Self.marker]) { current, _ in current }
        for (name, data) in outputs {
            try Task.checkCancellation()
            try Self.write(data, as: name, in: descriptor)
            written.append(name)
        }
        let identity = try Self.identity(of: descriptor)
        try verifySources()
        try Task.checkCancellation()
        guard renameatx_np(project, staged, project, directory, UInt32(RENAME_EXCL)) == 0 else {
            if errno == EEXIST { throw NotesOrganizer.Issue.outputExists(directory) }
            throw Self.systemError()
        }
        committed = true
        return identity
    }

    func undo(_ documents: [String: Data], in directory: String, identity: Identity) throws {
        let descriptor = openat(project, directory, O_RDONLY | O_DIRECTORY | O_NOFOLLOW | O_CLOEXEC)
        guard descriptor >= 0 else { throw NotesOrganizer.Issue.outputChanged(directory) }
        defer { close(descriptor) }
        let outputs = documents.merging([Self.markerName: Self.marker]) { current, _ in current }
        try Self.verify(outputs, in: descriptor, identity: identity, path: directory)
        try Task.checkCancellation()

        // Remove the batch from project view before unlinking files, excluding concurrent installs.
        let staged = ".mdpress-undo-" + UUID().uuidString
        guard renameatx_np(project, directory, project, staged, UInt32(RENAME_EXCL)) == 0 else { throw Self.systemError() }
        var removed: [String] = []
        do {
            let detached = openat(project, staged, O_RDONLY | O_DIRECTORY | O_NOFOLLOW | O_CLOEXEC)
            guard detached >= 0 else { throw NotesOrganizer.Issue.outputChanged(directory) }
            defer { close(detached) }
            try Self.verify(outputs, in: detached, identity: identity, path: directory)
            for (name, expected) in outputs {
                guard (try? Self.read(name, from: detached, limit: expected.count)) == expected else {
                    throw NotesOrganizer.Issue.outputChanged("\(directory)/\(name)")
                }
                guard unlinkat(detached, name, 0) == 0 else { throw Self.systemError() }
                removed.append(name)
            }
            guard unlinkat(project, staged, AT_REMOVEDIR) == 0 else { throw Self.systemError() }
        } catch {
            // Reinstall only the original generated bytes that were removed. Preserve any intervening changes.
            var restored = true
            for name in removed {
                if let data = outputs[name] {
                    do { try Self.write(data, as: name, in: descriptor) }
                    catch { restored = false }
                }
            }
            if renameatx_np(project, staged, project, directory, UInt32(RENAME_EXCL)) != 0 {
                throw NotesOrganizer.Issue.outputChanged(staged)
            }
            if !restored { throw NotesOrganizer.Issue.outputChanged(directory) }
            throw error
        }
    }

    private static func verify(_ expected: [String: Data], in descriptor: Int32, identity: Identity, path: String) throws {
        guard try Self.identity(of: descriptor) == identity,
              try names(in: descriptor) == Set(expected.keys) else { throw NotesOrganizer.Issue.outputChanged(path) }
        for (name, data) in expected {
            guard (try? read(name, from: descriptor, limit: data.count)) == data else {
                throw NotesOrganizer.Issue.outputChanged("\(path)/\(name)")
            }
        }
    }

    private static func names(in descriptor: Int32) throws -> Set<String> {
        let copy = openat(descriptor, ".", O_RDONLY | O_DIRECTORY | O_NOFOLLOW | O_CLOEXEC)
        guard copy >= 0 else { throw systemError() }
        guard let entries = fdopendir(copy) else {
            let error = systemError()
            close(copy)
            throw error
        }
        defer { closedir(entries) }
        var names = Set<String>()
        while true {
            errno = 0
            guard let entry = readdir(entries) else {
                if errno != 0 { throw systemError() }
                return names
            }
            let name = withUnsafeBytes(of: entry.pointee.d_name) { bytes in
                String(decoding: bytes.prefix(Int(entry.pointee.d_namlen)), as: UTF8.self)
            }
            if name != "." && name != ".." { names.insert(name) }
        }
    }

    private static func write(_ data: Data, as name: String, in directory: Int32) throws {
        let file = openat(directory, name, O_WRONLY | O_CREAT | O_EXCL | O_NOFOLLOW | O_CLOEXEC, 0o644)
        guard file >= 0 else { throw systemError() }
        let writer = FileHandle(fileDescriptor: file, closeOnDealloc: true)
        defer { try? writer.close() }
        do {
            try writer.write(contentsOf: data)
        } catch {
            unlinkat(directory, name, 0)
            throw error
        }
    }

    private static func identity(of descriptor: Int32) throws -> Identity {
        var information = stat()
        guard fstat(descriptor, &information) == 0 else { throw systemError() }
        return Identity(device: information.st_dev, inode: information.st_ino)
    }

    private static func read(_ path: String, from directory: Int32, limit: Int) throws -> Data {
        guard let reader = FolderProjectIndex.openTextFile(path, in: directory) else {
            throw CocoaError(.fileReadNoSuchFile)
        }
        defer { try? reader.close() }
        let data = try reader.read(upToCount: limit + 1) ?? Data()
        guard data.count <= limit else { throw CocoaError(.fileReadTooLarge) }
        return data
    }

    private static func systemError() -> POSIXError {
        POSIXError(POSIXErrorCode(rawValue: errno) ?? .EIO)
    }
}

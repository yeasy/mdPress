import CryptoKit
import Darwin
import Foundation

/// The numbers and words an index is searched in, laid out one after another
/// so they can be read straight from a file. A mapped file costs the app no
/// memory of its own: macOS reads the parts a question touches and drops them
/// again when it needs the room.
///
/// The app writes these files for itself, in the byte order of the Mac it
/// runs on. A checksum is compared when a file is opened, so what is read
/// afterwards can be trusted.
final class BookIndexFile: @unchecked Sendable {
    enum Kind: UInt32, CaseIterable {
        case passages = 1, graph

        var name: String {
            switch self {
            case .passages: "passages.index"
            case .graph: "sections.index"
            }
        }
    }

    /// Raise when the layout, or the way text is split into words, changes.
    private static let format: UInt32 = 1
    private static let magic: UInt64 = 0x5844_4950_444D // "MDPIDX"
    private static let headerSize = 96
    /// Every part starts at a multiple of this, as the widest number needs.
    private static let alignment = 8

    private let base: UnsafeRawPointer
    private let size: Int
    private let parts: [Range<Int>]

    private init(base: UnsafeRawPointer, size: Int, parts: [Range<Int>]) {
        self.base = base
        self.size = size
        self.parts = parts
    }

    deinit {
        munmap(UnsafeMutableRawPointer(mutating: base), size)
    }

    // MARK: - Reading

    /// Numbers of one kind, which keep their file open.
    struct Numbers<Element: Sendable>: RandomAccessCollection, @unchecked Sendable {
        private let file: BookIndexFile
        private let start: UnsafePointer<Element>
        let count: Int

        fileprivate init(file: BookIndexFile, range: Range<Int>) {
            self.file = file
            start = (file.base + range.lowerBound).assumingMemoryBound(to: Element.self)
            count = range.count / MemoryLayout<Element>.stride
        }

        var startIndex: Int { 0 }
        var endIndex: Int { count }

        subscript(index: Int) -> Element {
            precondition(index >= 0 && index < count)
            return withExtendedLifetime(file) { start[index] }
        }
    }

    /// Strings, each made when it is asked for.
    struct Strings: RandomAccessCollection, Sendable {
        private let ends: Numbers<UInt32>
        private let bytes: Numbers<UInt8>

        fileprivate init(ends: Numbers<UInt32>, bytes: Numbers<UInt8>) {
            self.ends = ends
            self.bytes = bytes
        }

        var startIndex: Int { 0 }
        var endIndex: Int { ends.count }

        private func range(_ index: Int) -> Range<Int> {
            (index == 0 ? 0 : Int(ends[index - 1]))..<Int(ends[index])
        }

        subscript(index: Int) -> String { bytes.withBytes(range(index)) { String(decoding: $0, as: UTF8.self) } }

        func isEqual(_ index: Int, to string: String) -> Bool { order(index, string) == 0 }

        /// Where `string` is among strings sorted by `BookIndexFile.precedes`.
        func firstIndex(ofSorted string: String) -> Int? {
            var low = 0, high = count
            while low < high {
                let middle = (low + high) / 2
                let order = order(middle, string)
                if order == 0 { return middle }
                if order < 0 { low = middle + 1 } else { high = middle }
            }
            return nil
        }

        /// Negative when the string at `index` comes before `string`, by their bytes.
        private func order(_ index: Int, _ string: String) -> Int {
            var string = string
            return bytes.withBytes(range(index)) { mine in
                string.withUTF8 { other in
                    let order = memcmp(mine.baseAddress ?? other.baseAddress, other.baseAddress ?? mine.baseAddress,
                                       Swift.min(mine.count, other.count))
                    return order == 0 ? mine.count - other.count : Int(order)
                }
            }
        }
    }

    /// Reads a file's parts in the order they were added.
    struct Reader {
        fileprivate let file: BookIndexFile
        private var next = 0

        fileprivate init(_ file: BookIndexFile) { self.file = file }

        private mutating func part() -> Range<Int> {
            defer { next += 1 }
            return file.parts[next]
        }

        mutating func numbers() -> Numbers<UInt32> { Numbers(file: file, range: part()) }
        mutating func fractions() -> Numbers<Double> { Numbers(file: file, range: part()) }
        mutating func strings() -> Strings {
            let ends = numbers()
            return Strings(ends: ends, bytes: Numbers(file: file, range: part()))
        }
    }

    var reader: Reader { Reader(self) }

    /// Opens the index written for exactly the text whose digest is `source`.
    static func open(_ url: URL, kind: Kind, source: SHA256Digest) -> BookIndexFile? {
        let descriptor = Darwin.open(url.path, O_RDONLY | O_NOFOLLOW | O_CLOEXEC)
        guard descriptor >= 0 else { return nil }
        defer { close(descriptor) }
        var info = stat()
        guard fstat(descriptor, &info) == 0, info.st_mode & S_IFMT == S_IFREG, info.st_uid == getuid(),
              info.st_size >= headerSize, info.st_size < 1 << 31,
              let address = mmap(nil, Int(info.st_size), PROT_READ, MAP_PRIVATE, descriptor, 0), address != MAP_FAILED
        else { return nil }
        let size = Int(info.st_size)
        let bytes = UnsafeRawBufferPointer(start: address, count: size)
        guard let parts = parts(in: bytes, kind: kind, source: source) else {
            munmap(address, size)
            return nil
        }
        return BookIndexFile(base: UnsafeRawPointer(address), size: size, parts: parts)
    }

    private static func parts(in bytes: UnsafeRawBufferPointer, kind: Kind, source: SHA256Digest) -> [Range<Int>]? {
        guard bytes.loadUnaligned(as: UInt64.self) == magic,
              bytes.loadUnaligned(fromByteOffset: 8, as: UInt32.self) == format,
              bytes.loadUnaligned(fromByteOffset: 12, as: UInt32.self) == kind.rawValue,
              source.withUnsafeBytes({ $0.elementsEqual(bytes[16..<48]) }),
              SHA256.hash(data: UnsafeRawBufferPointer(rebasing: bytes[80...])).withUnsafeBytes({ $0.elementsEqual(bytes[48..<80]) })
        else { return nil }
        let count = Int(bytes.loadUnaligned(fromByteOffset: 80, as: UInt64.self))
        return table(count, in: bytes)
    }

    private static func table(_ count: Int, in bytes: UnsafeRawBufferPointer) -> [Range<Int>] {
        (0..<count).map { part in
            let entry = headerSize + part * 16
            let start = Int(bytes.loadUnaligned(fromByteOffset: entry, as: UInt64.self))
            return start..<start + Int(bytes.loadUnaligned(fromByteOffset: entry + 8, as: UInt64.self))
        }
    }

    // MARK: - Writing

    /// Collects an index's parts, then writes them in one piece.
    struct Writer {
        private var parts: [Data] = []

        mutating func add(_ numbers: [UInt32]) { numbers.withUnsafeBytes { parts.append(Data($0)) } }
        mutating func add(_ fractions: [Double]) { fractions.withUnsafeBytes { parts.append(Data($0)) } }
        mutating func add(_ strings: some Sequence<String>) {
            var ends: [UInt32] = []
            var bytes = Data()
            for string in strings {
                bytes.append(contentsOf: string.utf8)
                ends.append(UInt32(bytes.count))
            }
            add(ends)
            parts.append(bytes)
        }

        /// The finished index: read from `url` when it could be written
        /// there, or else kept in memory.
        consuming func finish(_ kind: Kind, source: SHA256Digest?, at url: URL?) -> BookIndexFile {
            var position = headerSize + parts.count * 16
            var table: [Range<Int>] = []
            for part in parts {
                position = (position + alignment - 1) / alignment * alignment
                table.append(position..<position + part.count)
                position += part.count
            }
            let size = position
            // Zeroed pages of its own, which macOS has back at once when they are let go.
            guard let pages = mmap(nil, size, PROT_READ | PROT_WRITE, MAP_PRIVATE | MAP_ANON, -1, 0), pages != MAP_FAILED else {
                preconditionFailure("No memory left for a book's index")
            }
            let memory = UnsafeMutableRawBufferPointer(start: pages, count: size)
            memory.storeBytes(of: magic, as: UInt64.self)
            memory.storeBytes(of: format, toByteOffset: 8, as: UInt32.self)
            memory.storeBytes(of: kind.rawValue, toByteOffset: 12, as: UInt32.self)
            memory.storeBytes(of: UInt64(parts.count), toByteOffset: 80, as: UInt64.self)
            for (number, range) in table.enumerated() {
                memory.storeBytes(of: UInt64(range.lowerBound), toByteOffset: headerSize + number * 16, as: UInt64.self)
                memory.storeBytes(of: UInt64(range.count), toByteOffset: headerSize + number * 16 + 8, as: UInt64.self)
                parts[number].withUnsafeBytes { UnsafeMutableRawBufferPointer(rebasing: memory[range]).copyMemory(from: $0) }
                parts[number] = Data()
            }
            if let source, let url {
                source.withUnsafeBytes { UnsafeMutableRawBufferPointer(rebasing: memory[16..<48]).copyMemory(from: $0) }
                SHA256.hash(data: UnsafeRawBufferPointer(rebasing: UnsafeRawBufferPointer(memory)[80...]))
                    .withUnsafeBytes { UnsafeMutableRawBufferPointer(rebasing: memory[48..<80]).copyMemory(from: $0) }
                let data = Data(bytesNoCopy: memory.baseAddress!, count: size, deallocator: .none)
                if (try? data.write(to: url, options: .atomic)) != nil {
                    chmod(url.path, 0o600)
                    if let file = BookIndexFile.open(url, kind: kind, source: source) {
                        munmap(pages, size)
                        return file
                    }
                }
            }
            return BookIndexFile(base: UnsafeRawPointer(pages), size: size, parts: table)
        }
    }

    // MARK: - Where they are kept

    /// Where the index of a built book goes: beside the pages of a preview
    /// the app made, which is deleted with them. Nil for any other folder.
    static func url(_ kind: Kind, for site: URL) -> URL? {
        let folder = site.deletingLastPathComponent().resolvingSymlinksInPath()
        let temporary = FileManager.default.temporaryDirectory.resolvingSymlinksInPath()
        guard folder.lastPathComponent.hasPrefix("mdpress-"),
              UUID(uuidString: String(folder.lastPathComponent.dropFirst("mdpress-".count))) != nil,
              folder.deletingLastPathComponent().path == temporary.path else { return nil }
        return folder.appendingPathComponent(kind.name)
    }
}

extension BookIndexFile.Numbers where Element == UInt8 {
    fileprivate func withBytes<Result>(_ range: Range<Int>, _ body: (UnsafeBufferPointer<UInt8>) -> Result) -> Result {
        precondition(range.lowerBound >= 0 && range.upperBound <= count)
        return withExtendedLifetime(file) { body(UnsafeBufferPointer(start: start + range.lowerBound, count: range.count)) }
    }
}

/// The search index of a built book, as the site build writes it: one record
/// for each page, then one for each heading.
struct BookIndexSource {
    struct Entry: Decodable {
        let t: String
        let f: String?
        let x: String?
        let l: [Link]?
        let i: Int?
        let h: String?
        let o: Int?
        /// Where the heading's title ends; absent when the build could not find it in the page.
        let e: Int?
        /// On a page record, marks the book's generated glossary.
        let d: Bool?
    }

    struct Link: Decodable {
        let t: String
        let f: String?
        let s: String?
        let x: String?
    }

    static let sizeLimit = 24 * 1024 * 1024

    let data: Data
    let digest: SHA256Digest

    init(in directory: URL) throws {
        let url = directory.appendingPathComponent("search-index.json")
        let size = try url.resourceValues(forKeys: [.fileSizeKey]).fileSize ?? 0
        guard size <= Self.sizeLimit else { throw CocoaError(.fileReadTooLarge) }
        data = try Data(contentsOf: url, options: .mappedIfSafe)
        digest = SHA256.hash(data: data)
    }

    /// The records, also when the engine wrote them for a folder of files.
    func entries() throws -> [Entry] {
        try autoreleasepool {
            if data.first(where: { !" \n\r\t".utf8.contains($0) }) == UInt8(ascii: "{") {
                return try JSONDecoder().decode(Project.self, from: data).entries
            }
            return try JSONDecoder().decode([Entry].self, from: data)
        }
    }

    private struct Project: Decodable { let entries: [Entry] }
}

/// Words by number while an index is made. Building on an earlier index, its
/// words keep their numbers, so what was counted for text that has not
/// changed can be taken over as it is.
struct BookIndexVocabulary {
    private let known: BookIndexFile.Strings?
    private let knownCount: Int
    private var added: [String: UInt32] = [:]

    init(known: BookIndexFile.Strings?) {
        self.known = known
        knownCount = known?.count ?? 0
    }

    var count: Int { knownCount + added.count }

    mutating func number(of word: String) -> UInt32 {
        if let known, let number = known.firstIndex(ofSorted: Self.canonical(word)) { return UInt32(number) }
        if let number = added[word] { return number }
        let number = UInt32(count)
        added[word] = number
        return number
    }

    /// The words in use, sorted, and the place of each in that order.
    func sorted(using isUsed: [Bool]) -> (words: [String], places: [UInt32]) {
        var words: [(word: String, number: UInt32)] = []
        for number in 0..<knownCount where isUsed[number] { words.append((known![number], UInt32(number))) }
        for (word, number) in added where isUsed[Int(number)] { words.append((Self.canonical(word), number)) }
        words.sort { Self.precedes($0.word, $1.word) }
        var places = [UInt32](repeating: .max, count: count)
        for (place, entry) in words.enumerated() { places[Int(entry.number)] = UInt32(place) }
        return (words.map(\.word), places)
    }

    /// Words are compared by their bytes, so two spellings of one character
    /// have to be made the same first, as comparing strings does.
    static func canonical(_ word: String) -> String {
        let isPlain = word.unicodeScalars.allSatisfy {
            $0.value < 0x300 || (0x4E00...0x9FFF).contains($0.value) || (0x3041...0x3096).contains($0.value)
                || (0x30A1...0x30FA).contains($0.value)
        }
        return isPlain ? word : word.precomposedStringWithCanonicalMapping
    }

    private static func precedes(_ first: String, _ second: String) -> Bool {
        first.utf8.lexicographicallyPrecedes(second.utf8)
    }
}

/// Counts words section by section, in one row of (word, count) for each.
struct BookIndexTally {
    private(set) var starts: [UInt32] = [0]
    private(set) var words: [UInt32] = []
    private(set) var counts: [UInt32] = []

    mutating func add(_ row: some Sequence<(word: UInt32, count: UInt32)>) {
        for (word, count) in row {
            words.append(word)
            counts.append(count)
        }
        starts.append(UInt32(words.count))
    }

    /// The same rows with each word renumbered to its place, in that order.
    func sorted(by places: [UInt32]) -> Self {
        var sorted = Self()
        for index in 0..<rowCount {
            sorted.add(row(index).map { (word: places[Int(words[$0])], count: counts[$0]) }.sorted { $0.word < $1.word })
        }
        return sorted
    }

    var rowCount: Int { starts.count - 1 }
    func row(_ index: Int) -> Range<Int> { Int(starts[index])..<Int(starts[index + 1]) }
}

/// Tells whether a section still says the same.
struct BookIndexFingerprint: Hashable {
    let high: UInt64
    let low: UInt64

    init(_ parts: String...) {
        var hash = SHA256()
        for var part in parts {
            part.withUTF8 { bytes in
                withUnsafeBytes(of: UInt64(bytes.count)) { hash.update(bufferPointer: $0) }
                hash.update(bufferPointer: UnsafeRawBufferPointer(bytes))
            }
        }
        (high, low) = hash.finalize().withUnsafeBytes {
            ($0.loadUnaligned(as: UInt64.self), $0.loadUnaligned(fromByteOffset: 8, as: UInt64.self))
        }
    }

    init(_ numbers: BookIndexFile.Numbers<UInt32>, at index: Int) {
        func pair(_ offset: Int) -> UInt64 { UInt64(numbers[index * 4 + offset]) | UInt64(numbers[index * 4 + offset + 1]) << 32 }
        high = pair(0)
        low = pair(2)
    }

    var numbers: [UInt32] {
        [UInt32(truncatingIfNeeded: high), UInt32(truncatingIfNeeded: high >> 32),
         UInt32(truncatingIfNeeded: low), UInt32(truncatingIfNeeded: low >> 32)]
    }

    /// Where each fingerprint of an earlier index is.
    static func places(in numbers: BookIndexFile.Numbers<UInt32>) -> [Self: Int] {
        Dictionary((0..<numbers.count / 4).map { (Self(numbers, at: $0), $0) }, uniquingKeysWith: { first, _ in first })
    }
}

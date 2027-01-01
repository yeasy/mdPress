import AppKit
import ImageIO
import SwiftUI

extension Color {
    init(rgb: UInt32) {
        self.init(.sRGB, red: Double((rgb >> 16) & 0xff) / 255, green: Double((rgb >> 8) & 0xff) / 255, blue: Double(rgb & 0xff) / 255)
    }

    /// A color as the engine writes it, "#27435f".
    init?(hex: String) {
        guard hex.hasPrefix("#"), hex.count == 7, let value = UInt32(hex.dropFirst(), radix: 16) else { return nil }
        self.init(rgb: value)
    }
}

/// The colors of the shelf and the welcome page.
struct ShelfPalette {
    let ground: Color, band: Color, field: Color, ink: Color, muted: Color, line: Color, track: Color
    let isDark: Bool

    init(_ scheme: ColorScheme, appearance: ReaderAppearance) {
        isDark = scheme == .dark
        func pick(_ pair: (light: UInt32, dark: UInt32), green: UInt32? = nil) -> Color {
            Color(rgb: scheme == .dark ? pair.dark : appearance == .warm ? green ?? pair.light : pair.light)
        }
        let green = ReaderLook.shelfGreen
        ground = Color(rgb: Self.groundColor(scheme, appearance: appearance))
        band = pick(ReaderLook.shelfBand, green: green.band)
        field = pick(ReaderLook.shelfField, green: green.field)
        ink = pick(ReaderLook.shelfInk)
        muted = pick(ReaderLook.shelfMuted)
        line = pick(ReaderLook.shelfLine, green: green.line)
        track = pick(ReaderLook.shelfTrack, green: green.track)
    }

    static func groundColor(_ scheme: ColorScheme, appearance: ReaderAppearance) -> UInt32 {
        scheme == .dark ? ReaderLook.shelfGround.dark : appearance == .warm ? ReaderLook.shelfGreen.ground : ReaderLook.shelfGround.light
    }
}

/// Small pictures of the covers, made off the main thread and kept in memory.
final class CoverThumbnails: @unchecked Sendable {
    static let shared = CoverThumbnails()

    private final class Entry {
        let image: CGImage
        let changed: Date?
        init(image: CGImage, changed: Date?) {
            self.image = image
            self.changed = changed
        }
    }

    private let cache = NSCache<NSString, Entry>()
    private let queue: OperationQueue = {
        let queue = OperationQueue()
        queue.qualityOfService = .userInitiated
        queue.maxConcurrentOperationCount = 4
        return queue
    }()

    init(limit: Int = 128 << 20) { cache.totalCostLimit = limit }

    /// The picture made before, for a view that appears again.
    func cached(_ path: String, pixels: Int) -> CGImage? {
        cache.object(forKey: key(path, pixels))?.image
    }

    /// The picture as the file is now, or nil when it is none.
    func image(_ path: String, pixels: Int) async -> CGImage? {
        await withCheckedContinuation { continuation in
            queue.addOperation { [self] in
                let changed = (try? FileManager.default.attributesOfItem(atPath: path))?[.modificationDate] as? Date
                if let entry = cache.object(forKey: key(path, pixels)), entry.changed == changed {
                    return continuation.resume(returning: entry.image)
                }
                guard let image = Self.make(path, pixels: pixels) else {
                    cache.removeObject(forKey: key(path, pixels))
                    return continuation.resume(returning: nil)
                }
                cache.setObject(Entry(image: image, changed: changed), forKey: key(path, pixels),
                                cost: image.bytesPerRow * image.height)
                continuation.resume(returning: image)
            }
        }
    }

    private func key(_ path: String, _ pixels: Int) -> NSString { "\(pixels):\(path)" as NSString }

    private static func make(_ path: String, pixels: Int) -> CGImage? {
        let url = URL(fileURLWithPath: path)
        // ImageIO reads no drawings, which AppKit does.
        if url.pathExtension.lowercased() == "svg" {
            guard let drawing = NSImage(contentsOf: url), drawing.size.width > 0, drawing.size.height > 0 else { return nil }
            let scale = CGFloat(pixels) / max(drawing.size.width, drawing.size.height)
            var frame = CGRect(x: 0, y: 0, width: drawing.size.width * scale, height: drawing.size.height * scale)
            return drawing.cgImage(forProposedRect: &frame, context: nil, hints: nil)
        }
        guard let source = CGImageSourceCreateWithURL(url as CFURL, [kCGImageSourceShouldCache: false] as CFDictionary) else { return nil }
        return CGImageSourceCreateThumbnailAtIndex(source, 0, [
            kCGImageSourceCreateThumbnailFromImageAlways: true,
            kCGImageSourceCreateThumbnailWithTransform: true,
            kCGImageSourceShouldCacheImmediately: true,
            kCGImageSourceThumbnailMaxPixelSize: pixels,
        ] as CFDictionary)
    }
}

/// A book seen from the front, in a frame that is there before its picture.
struct BookCover: View {
    /// What stands in place of a picture.
    enum Plate { case cloth, folder }

    let title: String
    var path: String?
    var cloth: ShelfBook.Cloth?
    var plate = Plate.cloth
    /// A book whose folder is known and nothing else yet.
    var isBlank = false
    let width: CGFloat
    /// Changes when the picture may be another one under the same name.
    var revision = 0
    var lift = Lift.rest

    enum Lift { case rest, hover, pressed }

    @Environment(\.colorScheme) private var scheme
    @Environment(\.accessibilityReduceMotion) private var reduceMotion
    @State private var image: CGImage?
    @State private var failed = false

    private var height: CGFloat { (width * 4 / 3).rounded() }
    /// Small covers in lists do not need the picture of a large one.
    private var pixels: Int { width > 72 ? 640 : 200 }
    private var corner: CGFloat { width > 72 ? ReaderLook.cornerSmall : ReaderLook.cornerSmall / 2 }

    init(title: String, path: String? = nil, cloth: ShelfBook.Cloth? = nil, plate: Plate = .cloth, isBlank: Bool = false,
         width: CGFloat, revision: Int = 0, lift: Lift = .rest) {
        self.title = title
        self.path = path
        self.cloth = cloth
        self.plate = plate
        self.isBlank = isBlank
        self.width = width
        self.revision = revision
        self.lift = lift
        _image = State(initialValue: path.flatMap { CoverThumbnails.shared.cached($0, pixels: width > 72 ? 640 : 200) })
    }

    private struct Request: Equatable {
        let path: String?
        let revision: Int
    }

    var body: some View {
        let isRaised = lift == .hover && !reduceMotion
        ZStack {
            if let image {
                Image(decorative: image, scale: 1)
                    .resizable()
                    .interpolation(.high)
                    .scaledToFill()
                    .frame(width: width, height: height)
                    .transition(.opacity)
            } else if plate == .folder {
                folder
            } else {
                board
            }
        }
        .frame(width: width, height: height)
        .overlay { binding }
        .clipShape(RoundedRectangle(cornerRadius: corner))
        .background {
            RoundedRectangle(cornerRadius: corner)
                .fill(scheme == .dark ? Color.black : Color(rgb: ReaderLook.shelfInk.light))
                .shadow(color: shade(0.20, 0.5), radius: width * 0.008, y: 1)
                .shadow(color: shade(isRaised ? 0.30 : 0.20, isRaised ? 0.6 : 0.45), radius: width * (isRaised ? 0.085 : 0.055),
                        x: width * 0.012, y: width * (isRaised ? 0.07 : 0.045))
        }
        .offset(y: isRaised ? -3 : 0)
        .scaleEffect(lift == .pressed && !reduceMotion ? 0.985 : 1)
        .animation(ReaderLook.quick, value: lift)
        .task(id: Request(path: path, revision: revision)) {
            guard let path else {
                if image != nil { image = nil }
                return
            }
            let found = await CoverThumbnails.shared.image(path, pixels: pixels)
            guard !Task.isCancelled else { return }
            failed = found == nil
            if found !== image {
                withAnimation(image == nil && !reduceMotion ? ReaderLook.slow : nil) { image = found }
            }
        }
        .accessibilityHidden(true)
    }

    private func shade(_ light: Double, _ dark: Double) -> Color {
        (scheme == .dark ? Color.black : Color(rgb: ReaderLook.shelfInk.light)).opacity(scheme == .dark ? dark : light)
    }

    /// The light on the joint beside the spine, and a hairline around pale covers.
    private var binding: some View {
        ZStack(alignment: .leading) {
            LinearGradient(stops: [
                .init(color: .black.opacity(0.16), location: 0),
                .init(color: .white.opacity(0.22), location: 0.30),
                .init(color: .black.opacity(0.14), location: 0.62),
                .init(color: .white.opacity(0.10), location: 0.80),
                .init(color: .clear, location: 1),
            ], startPoint: .leading, endPoint: .trailing)
                .frame(width: max(3, width * 0.07))
            LinearGradient(colors: [.white.opacity(0.07), .clear, .black.opacity(0.05)], startPoint: .topLeading, endPoint: .bottomTrailing)
                .frame(maxWidth: .infinity, maxHeight: .infinity)
            RoundedRectangle(cornerRadius: corner)
                .strokeBorder(scheme == .dark ? Color.white.opacity(0.10) : Color.black.opacity(0.08), lineWidth: 0.5)
        }
        .allowsHitTesting(false)
    }

    /// The cloth binding of a book without a cover, or the bare board while
    /// its picture is fetched.
    private var board: some View {
        let base = cloth.flatMap { Color(hex: $0.base) } ?? Color(rgb: ReaderLook.shelfCloth.base)
        let edge = cloth.flatMap { Color(hex: $0.edge) } ?? Color(rgb: ReaderLook.shelfCloth.edge)
        let ink = cloth.flatMap { Color(hex: $0.ink) } ?? Color(rgb: ReaderLook.shelfCloth.ink)
        let showsTitle = (path == nil || failed) && !isBlank
        return ZStack(alignment: .topLeading) {
            base
            edge.frame(width: width * 0.07)
            if showsTitle, width > 72 {
                ReaderLook.serif(title.first { $0.isLetter || $0.isNumber }.map { String($0).uppercased() } ?? "", width * 0.72)
                    .foregroundStyle(ink.opacity(0.09))
                    .fixedSize()
                    .frame(width: width * 0.9, height: height * 0.95, alignment: .bottomTrailing)
                    .offset(x: width * 0.03, y: height * 0.06)
                Rectangle()
                    .strokeBorder(ink.opacity(0.32), lineWidth: 0.75)
                    .padding(.leading, width * 0.125)
                    .padding([.top, .trailing, .bottom], width * 0.055)
                VStack(alignment: .leading, spacing: width * 0.065) {
                    ReaderLook.serif(title, max(ReaderLook.size9, width * 0.105))
                        .lineLimit(5)
                        .minimumScaleFactor(0.7)
                        .fixedSize(horizontal: false, vertical: true)
                    Rectangle().frame(width: width * 0.16, height: 1).opacity(0.6)
                }
                .foregroundStyle(ink)
                .padding(.leading, width * 0.20)
                .padding(.trailing, width * 0.12)
                .padding(.top, width * 0.16)
            }
        }
    }

    /// A folder opened for its files, which is no book.
    private var folder: some View {
        ZStack {
            scheme == .dark ? Color(rgb: ReaderLook.shelfField.dark) : Color(rgb: ReaderLook.shelfField.light)
            Image(systemName: "folder")
                .font(.system(size: width * 0.3, weight: .ultraLight))
                .foregroundStyle(scheme == .dark ? Color(rgb: ReaderLook.shelfMuted.dark) : Color(rgb: ReaderLook.shelfMuted.light))
        }
    }
}

/// How much of a book was read, as a thread below its cover.
struct ReadingThread: View {
    let progress: Double?
    let track: Color

    var body: some View {
        GeometryReader { area in
            if let progress {
                Capsule().fill(track)
                Capsule().fill(.tint).frame(width: max(area.size.height, area.size.width * min(1, progress)))
            }
        }
        .frame(height: 2.5)
        .accessibilityHidden(true)
    }
}

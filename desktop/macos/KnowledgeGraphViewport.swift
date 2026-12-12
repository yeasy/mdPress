import AppKit
import SwiftUI

/// Per-layer view state belongs to Knowledge Home, not to the graph view that
/// is removed while the reader visits a concept or goes back through history.
final class KnowledgeGraphViewportHistory {
    struct Position {
        var center: CGPoint
        var zoom: CGFloat
    }

    private var positions: [String: Position] = [:]
    private var order: [String] = []

    subscript(key: String) -> Position? { positions[key] }

    func remember(_ position: Position, for key: String) {
        order.removeAll { $0 == key }
        order.append(key)
        positions[key] = position
        if order.count > 32 { positions.removeValue(forKey: order.removeFirst()) }
    }

    /// Offset in top-leading document coordinates. Clamp after resizing so a
    /// saved position remains meaningful with a smaller graph or larger window.
    static func origin(center: CGPoint, canvas: CGSize, viewport: CGSize) -> CGPoint {
        CGPoint(x: min(max(0, center.x - viewport.width / 2), max(0, canvas.width - viewport.width)),
                y: min(max(0, center.y - viewport.height / 2), max(0, canvas.height - viewport.height)))
    }
}

/// A native two-dimensional scroller for the existing SwiftUI graph canvas.
/// Hosting the canvas directly gives us the actual viewport's size and offset
/// on macOS 13, without searching SwiftUI's private scroll-view hierarchy.
struct KnowledgeGraphViewport<Content: View>: NSViewRepresentable {
    var canvas: CGSize
    var zoom: CGFloat
    var startingCenter: CGPoint?
    var onPosition: (KnowledgeGraphViewportHistory.Position) -> Void
    var content: Content

    func makeNSView(context: Context) -> ScrollHost {
        let scroll = ScrollHost()
        let hosting = NSHostingView(rootView: content)
        hosting.sizingOptions = []
        scroll.hostedContent = hosting

        let document = TopLeadingDocument()
        document.addSubview(hosting)
        scroll.documentView = document
        scroll.hasVerticalScroller = true
        scroll.hasHorizontalScroller = true
        scroll.autohidesScrollers = true
        scroll.drawsBackground = false
        scroll.contentView.postsBoundsChangedNotifications = true
        scroll.boundsObserver = NotificationCenter.default.addObserver(
            forName: NSView.boundsDidChangeNotification, object: scroll.contentView, queue: .main
        ) { [weak scroll] _ in
            MainActor.assumeIsolated { scroll?.recordPosition() }
        }
        return scroll
    }

    func updateNSView(_ scroll: ScrollHost, context: Context) {
        (scroll.hostedContent as? NSHostingView<Content>)?.rootView = content
        scroll.onPosition = onPosition
        scroll.configure(canvas: canvas, zoom: zoom, startingCenter: startingCenter)
    }

    private final class TopLeadingDocument: NSView {
        override var isFlipped: Bool { true }
    }

    final class ScrollHost: NSScrollView {
        fileprivate var hostedContent: NSView?
        fileprivate var boundsObserver: NSObjectProtocol?
        fileprivate var onPosition: ((KnowledgeGraphViewportHistory.Position) -> Void)?
        private var canvas = CGSize.zero
        private var zoom: CGFloat = 1
        private var positioned = false
        private var pending = false
        private var pendingCenter: CGPoint?
        private var restoring = false

        deinit {
            if let boundsObserver { NotificationCenter.default.removeObserver(boundsObserver) }
        }

        fileprivate func configure(canvas: CGSize, zoom: CGFloat, startingCenter: CGPoint?) {
            guard !positioned || self.canvas != canvas || self.zoom != zoom else { return }
            if positioned, !pending {
                let visible = documentVisibleRect
                pendingCenter = CGPoint(x: visible.midX / self.zoom, y: visible.midY / self.zoom)
            } else if !positioned {
                pendingCenter = startingCenter
            }
            self.canvas = canvas
            self.zoom = zoom
            pending = true
            needsLayout = true
        }

        override func layout() {
            super.layout()
            guard pending, let documentView,
                  contentView.bounds.width > 0, contentView.bounds.height > 0 else { return }
            restoring = true
            let frame = CGRect(origin: .zero, size: canvas)
            documentView.frame = frame
            hostedContent?.frame = frame
            // Setting the frame can change the viewport if legacy scrollers
            // take up space. Use its final dimensions rather than an estimate.
            tile()
            let point = pendingCenter.map { CGPoint(x: $0.x * zoom, y: $0.y * zoom) }
            let origin = point.map {
                KnowledgeGraphViewportHistory.origin(center: $0, canvas: canvas, viewport: contentView.bounds.size)
            } ?? .zero
            contentView.scroll(to: contentView.convert(origin, from: documentView))
            reflectScrolledClipView(contentView)
            pending = false
            pendingCenter = nil
            positioned = true
            restoring = false
            recordPosition()
        }

        fileprivate func recordPosition() {
            guard positioned, !pending, !restoring else { return }
            let visible = documentVisibleRect
            guard visible.width > 0, visible.height > 0 else { return }
            onPosition?(.init(center: CGPoint(x: visible.midX / zoom, y: visible.midY / zoom), zoom: zoom))
        }
    }
}

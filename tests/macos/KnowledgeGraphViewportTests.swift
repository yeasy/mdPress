import AppKit
import SwiftUI

/// Uses an offscreen window and a synthetic canvas, without opening books or
/// modifying any application preferences.
@main
@MainActor
struct KnowledgeGraphViewportTests {
    private static func require(_ condition: @autoclosure () -> Bool, _ message: String) {
        if !condition() { fputs("FAIL: \(message)\n", stderr); exit(1) }
    }

    private static func near(_ a: CGPoint, _ b: CGPoint) -> Bool {
        abs(a.x - b.x) < 2 && abs(a.y - b.y) < 2
    }

    static func main() {
        let app = NSApplication.shared
        app.setActivationPolicy(.prohibited)
        Task {
            await run()
            print("Knowledge graph viewport checks passed.")
            exit(0)
        }
        app.run()
    }

    private static func run() async {
        let history = KnowledgeGraphViewportHistory()
        let focus = CGPoint(x: 450, y: 405)
        let graphSize = CGSize(width: 900, height: 810)
        let size = CGSize(width: 480, height: 370)
        require(!CGRect(origin: .zero, size: size).contains(focus), "baseline origin hides the focused concept")
        require(KnowledgeGraphViewportHistory.origin(center: focus, canvas: graphSize, viewport: size)
                == CGPoint(x: 210, y: 220), "proposed center translation")
        require(KnowledgeGraphViewportHistory.origin(center: CGPoint(x: -10, y: 800), canvas: graphSize, viewport: size)
                == CGPoint(x: 0, y: 440), "center outside the document clamps to edges")
        require(KnowledgeGraphViewportHistory.origin(center: focus, canvas: size, viewport: graphSize) == .zero,
                "oversize viewport cannot create a negative scroll range")

        let window = NSWindow(contentRect: NSRect(origin: .zero, size: size),
                              styleMask: [.borderless], backing: .buffered, defer: false)
        func content(_ key: String, zoom: CGFloat, center: CGPoint?) -> some View {
            let scaled = CGSize(width: graphSize.width * zoom, height: graphSize.height * zoom)
            return KnowledgeGraphViewport(
                canvas: scaled, zoom: zoom, startingCenter: center,
                onPosition: { history.remember($0, for: key) },
                content: Rectangle().fill(.clear).frame(width: scaled.width, height: scaled.height)
            ).id(key)
        }

        let host = NSHostingView(rootView: content("concept:focus", zoom: 1, center: focus))
        window.contentView = host

        func scrollHost() async -> NSScrollView {
            for _ in 0..<30 {
                host.layoutSubtreeIfNeeded()
                if let scroll = findScroll(in: host), scroll.documentVisibleRect.width > 0 {
                    scroll.layoutSubtreeIfNeeded()
                    if scroll.documentView?.frame.width ?? 0 > 0 { return scroll }
                }
                try? await Task.sleep(for: .milliseconds(15))
            }
            fputs("FAIL: native graph viewport did not attach and lay out\n", stderr)
            exit(1)
        }

        /// SwiftUI can replace a layer's view a moment after the root view
        /// changes, so look again until the new layer has settled.
        func settled(_ check: (NSScrollView) -> Bool) async -> NSScrollView {
            var scroll = await scrollHost()
            for _ in 0..<60 where !check(scroll) {
                try? await Task.sleep(for: .milliseconds(15))
                scroll = await scrollHost()
            }
            return scroll
        }
        func center(_ scroll: NSScrollView, zoom: CGFloat) -> CGPoint {
            CGPoint(x: scroll.documentVisibleRect.midX / zoom, y: scroll.documentVisibleRect.midY / zoom)
        }

        let first = await scrollHost()
        require(first.documentView?.isFlipped == true, "graph coordinates start at the top")
        require(near(CGPoint(x: first.documentVisibleRect.midX, y: first.documentVisibleRect.midY), focus),
                "fresh focus appears in the middle of the real 480x370 scroll view: \(first.documentVisibleRect)")

        host.rootView = content("concept:focus", zoom: 1.15, center: focus)
        let zoomed = await scrollHost()
        zoomed.layoutSubtreeIfNeeded()
        guard let document = zoomed.documentView else { fatalError("Missing document") }
        let pan = CGPoint(x: 105, y: 290)
        zoomed.contentView.scroll(to: zoomed.contentView.convert(pan, from: document))
        zoomed.reflectScrolledClipView(zoomed.contentView)
        try? await Task.sleep(for: .milliseconds(30))
        guard let saved = history["concept:focus"] else { fatalError("Missing saved position") }
        require(saved.zoom == 1.15, "zoom is saved in the visited layer")
        require(near(zoomed.documentVisibleRect.origin, pan), "native scroll can pan in both directions")
        require(!near(saved.center, focus), "manual pan changes the remembered position")

        let other = CGPoint(x: 270, y: 300)
        host.rootView = content("topic:another", zoom: 1, center: other)
        let topic = await scrollHost()
        require(near(CGPoint(x: topic.documentVisibleRect.midX, y: topic.documentVisibleRect.midY), other),
                "a different layer uses its own focus")

        host.rootView = content("concept:focus", zoom: saved.zoom, center: saved.center)
        // The remembered position is the middle of the view, which stays put
        // when scroll bars change how much of the graph fits.
        let back = await settled { near(center($0, zoom: saved.zoom), saved.center) }
        require(near(center(back, zoom: saved.zoom), saved.center),
                "going back restores the previous two-axis pan: \(back.documentVisibleRect), saved \(saved.center), "
                + "panned to \(pan)")
        require(history["concept:focus"]?.zoom == 1.15, "going back restores zoom")
        require(history["topic:another"]?.zoom == 1, "the other layer keeps its own zoom")
        _ = window
    }

    private static func findScroll(in view: NSView) -> NSScrollView? {
        if let scroll = view as? NSScrollView { return scroll }
        return view.subviews.lazy.compactMap { findScroll(in: $0) }.first
    }
}

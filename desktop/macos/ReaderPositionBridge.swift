import WebKit

@MainActor
enum ReaderPositionBridge {
    static let world = WKContentWorld.world(name: "mdpress-reading-position")
    static let messageName = "mdpressReadingPosition"

    static let script = WKUserScript(source: """
        (() => {
            const headings = "#main-content :is(h1, h2, h3, h4, h5, h6)[id]";
            let session;
            let timer;
            const readingInset = () => (document.querySelector(".page-header")?.offsetHeight ?? 0) + 12;
            const maxScroll = () => document.scrollingElement.scrollHeight - window.innerHeight;

            function capture() {
                const chapter = document.querySelector("#main-content [data-reader-chapter]");
                if (!session || !chapter) return null;
                const scroll = Math.max(0, window.scrollY);
                const inset = readingInset();
                let anchor;
                for (const heading of document.querySelectorAll(headings)) {
                    const top = heading.getBoundingClientRect().top;
                    if (top > inset) break;
                    anchor = { id: heading.id, top };
                }
                const extent = maxScroll();
                return {
                    session,
                    url: location.href,
                    chapter: chapter.dataset.readerChapter,
                    chapterTitle: chapter.dataset.readerTitle,
                    anchor: anchor?.id ?? null,
                    offset: anchor ? inset - anchor.top : scroll,
                    fraction: extent > 0 ? Math.min(scroll / extent, 1) : 0
                };
            }

            function report() {
                clearTimeout(timer);
                timer = undefined;
                const position = capture();
                if (position) window.webkit.messageHandlers.mdpressReadingPosition.postMessage(position);
            }

            function scheduleReport() {
                if (session && timer === undefined) timer = setTimeout(report, 200);
            }

            window.__mdpressCapturePosition = capture;
            window.__mdpressStartPosition = (id, saved) => {
                if (saved) {
                    const anchor = saved.anchor && document.getElementById(saved.anchor);
                    let top = saved.offset;
                    if (anchor && anchor.matches(headings)) {
                        top += window.scrollY + anchor.getBoundingClientRect().top - readingInset();
                    } else if (saved.anchor && saved.fraction !== undefined) {
                        top = Math.max(0, maxScroll()) * saved.fraction;
                    }
                    const style = document.documentElement.style;
                    const behavior = style.scrollBehavior;
                    style.scrollBehavior = "auto";
                    window.scrollTo(0, top);
                    style.scrollBehavior = behavior;
                }
                session = id;
                report();
            };
            window.addEventListener("scroll", scheduleReport, { passive: true });
            window.addEventListener("pagehide", report);
            document.addEventListener("reader-page-change", scheduleReport);
            document.addEventListener("visibilitychange", () => {
                if (document.visibilityState === "hidden") report();
            });
        })()
        """, injectionTime: .atDocumentEnd, forMainFrameOnly: true, in: world)

    static func restorationArguments(_ position: ReadingPosition?) -> Any {
        guard let position else { return NSNull() }
        var values: [String: Any] = ["offset": position.offset]
        if let anchor = position.anchor { values["anchor"] = anchor }
        if let fraction = position.fraction { values["fraction"] = fraction }
        return values
    }
}

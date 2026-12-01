import WebKit

@MainActor
enum ReaderPositionBridge {
    static let world = WKContentWorld.world(name: "mdpress-reading-position")
    static let messageName = "mdpressReadingPosition"

    static let script = WKUserScript(source: """
        (() => {
            const headings = "#main-content :is(h1, h2, h3, h4, h5, h6)[id]";
            const passages = "#main-content :is(p, pre, figcaption, li:not(:has(li, p, pre)))";
            let session;
            let timer;
            const readingInset = () => (document.querySelector(".page-header")?.offsetHeight ?? 0) + 12;
            const maxScroll = () => document.scrollingElement.scrollHeight - window.innerHeight;

            function excerpt(text) {
                const compact = text.trim().replace(/\\s+/g, " ");
                return Array.from(compact.slice(0, 256)).slice(0, 112).join("").trimEnd();
            }

            function passageText(block) {
                return excerpt((block.matches("pre") ? block.querySelector("code") ?? block : block).textContent);
            }

            function uniquePassage(text, blocks = document.querySelectorAll(passages)) {
                let match;
                for (const block of blocks) {
                    if (passageText(block) !== text) continue;
                    if (match) return null;
                    match = block;
                }
                return match;
            }

            function visiblePassage(inset) {
                const blocks = document.querySelectorAll(passages);
                for (const block of blocks) {
                    const bounds = block.getBoundingClientRect();
                    if (bounds.height <= 0 || bounds.bottom <= inset) continue;
                    if (bounds.top > inset + 72 || bounds.top >= window.innerHeight) break;
                    const text = passageText(block);
                    if (text) {
                        return uniquePassage(text, blocks) ? { passage: text, passageOffset: inset - bounds.top } : {};
                    }
                }
                return {};
            }

            function sectionTitle(heading) {
                const anchor = heading?.firstChild;
                const title = heading?.textContent ?? "";
                return excerpt(anchor?.classList?.contains("header-anchor") ? title.slice(anchor.textContent.length) : title);
            }

            function capture(includePassage = false) {
                const chapter = document.querySelector("#main-content [data-reader-chapter]");
                if (!session || !chapter) return null;
                const scroll = Math.max(0, window.scrollY);
                const inset = readingInset();
                let anchor;
                for (const heading of document.querySelectorAll(headings)) {
                    const top = heading.getBoundingClientRect().top;
                    if (top > inset) break;
                    anchor = { heading, top };
                }
                const extent = maxScroll();
                return {
                    session,
                    url: location.href,
                    chapter: chapter.dataset.readerChapter,
                    chapterTitle: chapter.dataset.readerTitle,
                    anchor: anchor?.heading.id ?? null,
                    sectionTitle: sectionTitle(anchor?.heading) || null,
                    offset: anchor ? inset - anchor.top : scroll,
                    fraction: extent > 0 ? Math.min(scroll / extent, 1) : 0,
                    ...(includePassage ? visiblePassage(inset) : {})
                };
            }

            function report() {
                clearTimeout(timer);
                timer = undefined;
                const position = capture();
                if (!position) return false;
                window.webkit.messageHandlers.mdpressReadingPosition.postMessage(position);
                return true;
            }

            function scheduleReport() {
                if (session && timer === undefined) timer = setTimeout(report, 200);
            }

            function restore(saved) {
                const inset = readingInset();
                const block = saved.passage && uniquePassage(saved.passage);
                const bounds = block && block.getBoundingClientRect();
                const anchor = saved.anchor && document.getElementById(saved.anchor);
                let top = saved.offset;
                if (bounds && bounds.height > 0 && saved.passageOffset !== undefined) {
                    top = window.scrollY + bounds.top - inset + Math.min(saved.passageOffset, bounds.height - 1);
                } else if (anchor?.matches(`${headings}, #main-content dt[id]`)) {
                    top += window.scrollY + anchor.getBoundingClientRect().top - inset;
                } else if ((saved.anchor || saved.passage) && saved.fraction !== undefined) {
                    top = Math.max(0, maxScroll()) * saved.fraction;
                }
                const style = document.documentElement.style;
                const behavior = style.scrollBehavior;
                style.scrollBehavior = "auto";
                window.scrollTo(0, top);
                style.scrollBehavior = behavior;
            }

            window.__mdpressCapturePosition = capture;
            window.__mdpressStartPosition = (id, saved) => {
                if (saved) restore(saved);
                session = id;
                return report();
            };
            window.__mdpressJumpPosition = (id, saved) => {
                if (session !== id) return false;
                restore(saved);
                return report();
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
        if let passage = position.passage, let offset = position.passageOffset {
            values["passage"] = passage
            values["passageOffset"] = offset
        }
        return values
    }
}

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
            let searchBlock;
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
                scrollTo(top);
            }

            function scrollTo(top) {
                const style = document.documentElement.style;
                const behavior = style.scrollBehavior;
                style.scrollBehavior = "auto";
                window.scrollTo(0, top);
                style.scrollBehavior = behavior;
            }

            function searchText(value) {
                return value.normalize("NFKD").replace(/\\p{M}/gu, "").toLocaleLowerCase().replace(/\\s+/g, " ");
            }

            function textRange(block, text, occurrence) {
                const walker = document.createTreeWalker(block, NodeFilter.SHOW_TEXT, {
                    acceptNode: node => node.parentElement.closest(".header-anchor, [aria-hidden='true']")
                        ? NodeFilter.FILTER_REJECT : NodeFilter.FILTER_ACCEPT
                });
                let content = "";
                const nodes = [];
                for (let node; (node = walker.nextNode()); ) {
                    nodes.push({ node, start: content.length });
                    content += node.data;
                }
                let position = -1;
                for (let i = 0; i <= occurrence; i++) {
                    position = content.indexOf(text, position + 1);
                    if (position < 0) return null;
                }
                const end = position + text.length;
                const first = nodes.find(({ node, start }) => position < start + node.length);
                const last = nodes.find(({ node, start }) => end <= start + node.length);
                if (!first || !last) return null;
                const range = document.createRange();
                range.setStart(first.node, position - first.start);
                range.setEnd(last.node, end - last.start);
                return range;
            }

            function clearSearch() {
                searchBlock?.removeAttribute("data-mdpress-search-target");
                searchBlock = undefined;
                CSS.highlights?.delete("mdpress-folder-result");
            }

            function revealSearch(hit) {
                clearSearch();
                const term = searchText(hit.text).trim();
                const before = searchText(hit.before).trimStart();
                const after = searchText(hit.after).trimEnd();
                if (!term) return false;
                let best;
                const blocks = `${passages}, ${headings}, #main-content :is(th, td, dt, dd):not(:has(p, pre))`;
                for (const block of document.querySelectorAll(blocks)) {
                    const text = searchText(block.textContent);
                    let occurrence = 0;
                    for (let index = text.indexOf(term); index !== -1; index = text.indexOf(term, index + term.length)) {
                        if (!block.getClientRects().length) break;
                        const end = index + term.length;
                        const score = (before && text.slice(0, index).endsWith(before) ? before.length : 0)
                                    + (after && text.slice(end).startsWith(after) ? after.length : 0);
                        if (!best || score > best.score) best = { block, score, occurrence };
                        occurrence++;
                    }
                    if (best && best.score >= before.length + after.length) break;
                }
                if (!best) return false;

                if (!document.getElementById("mdpress-folder-result-style")) {
                    const style = document.createElement("style");
                    style.id = "mdpress-folder-result-style";
                    style.textContent = "[data-mdpress-search-target] { outline: 2px solid #bb801c; outline-offset: 3px; }"
                        + " ::highlight(mdpress-folder-result) { color: #211608; background: #ffdf85; }";
                    document.head.append(style);
                }
                const range = textRange(best.block, hit.text, best.occurrence);
                const bounds = range?.getBoundingClientRect() ?? best.block.getBoundingClientRect();
                if (range && CSS.highlights && typeof Highlight === "function") {
                    CSS.highlights.set("mdpress-folder-result", new Highlight(range));
                } else {
                    searchBlock = best.block;
                    searchBlock.setAttribute("data-mdpress-search-target", "");
                }
                scrollTo(window.scrollY + bounds.top - readingInset() - 8);
                return true;
            }

            window.__mdpressCapturePosition = capture;
            window.__mdpressStartPosition = (id, saved, hit) => {
                if (saved) restore(saved);
                if (hit) revealSearch(hit);
                session = id;
                return report();
            };
            window.__mdpressJumpPosition = (id, saved) => {
                if (session !== id) return false;
                clearSearch();
                restore(saved);
                return report();
            };
            window.__mdpressRevealSearch = (id, hit) => {
                if (session !== id) return false;
                if (!hit) { clearSearch(); return true; }
                return revealSearch(hit) && report();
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

    static func searchArguments(_ request: FolderSearchRequest?) -> Any {
        guard let hit = request?.hit else { return NSNull() }
        return ["text": hit.text, "before": hit.before, "after": hit.after]
    }
}

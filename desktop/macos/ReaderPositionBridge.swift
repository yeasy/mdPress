import WebKit

struct ReaderEditTarget {
    let source: String
    let heading: String?
    let text: String
    let before: String
    let after: String
    let offset: Int

    init?(_ data: [String: Any]) {
        guard let source = data["source"] as? String, !source.isEmpty,
              let text = data["text"] as? String, (1...160).contains(text.utf16.count),
              let before = data["before"] as? String, before.utf16.count <= 64,
              let after = data["after"] as? String, after.utf16.count <= 64,
              let offset = data["offset"] as? Int, (0...text.utf16.count).contains(offset) else { return nil }
        self.source = source
        self.heading = data["heading"] as? String
        self.text = text
        self.before = before
        self.after = after
        self.offset = offset
    }

    func hit(in source: String) -> FolderSearchHit? {
        let markdown = source as NSString
        var cursor = 0
        var best: (location: Int, score: Int)?
        var tied = false
        // Repeated snippets need corroborating text on either side.
        for _ in 0..<256 {
            let match = markdown.range(of: text, options: .literal,
                                       range: NSRange(location: cursor, length: markdown.length - cursor))
            if match.location == NSNotFound {
                guard let best, !tied, Range(NSRange(location: best.location, length: 0), in: source) != nil else {
                    return nil
                }
                return Self.caret(at: best.location)
            }
            cursor = NSMaxRange(match)
            let leftCount = min(match.location, before.utf16.count + 3)
            let rightCount = min(markdown.length - cursor, after.utf16.count + 3)
            let left = markdown.substring(with: NSRange(location: match.location - leftCount, length: leftCount))
            let right = markdown.substring(with: NSRange(location: cursor, length: rightCount))
            let score = Self.contextScore(left.utf16.reversed(), before.utf16.reversed())
                + Self.contextScore(right.utf16, after.utf16)
            if score > (best?.score ?? -1) {
                best = (match.location + offset, score)
                tied = false
            } else if score == best?.score {
                tied = true
            }
        }
        return nil
    }

    static func caret(at location: Int) -> FolderSearchHit {
        FolderSearchHit(text: "", before: "", after: "", range: NSRange(location: location, length: 0))
    }

    private static func contextScore<Text: Collection>(_ actual: Text, _ expected: Text) -> Int where Text.Element == UInt16 {
        let exact = zip(actual, expected).prefix { $0 == $1 }.count
        // Inline emphasis and code delimiters disappear in rendered text.
        let withoutMarkup = actual.drop(while: { [42, 95, 96, 126].contains($0) })
        return max(exact, zip(withoutMarkup, expected).prefix { $0 == $1 }.count)
    }
}

@MainActor
enum ReaderPositionBridge {
    static let world = WKContentWorld.world(name: "mdpress-reading-position")
    static let messageName = "mdpressReadingPosition"

    /// Two facing pages (pages.js) show the sections of a chapter, a page of
    /// the book each, one after another in the columns of one box. The one
    /// being read is #main-content.
    static let facingPages = #"""
        const sectionsShown = "#main-content, #mdpress-leaves > .content";
        const sectionOf = node => (node?.nodeType === Node.TEXT_NODE ? node.parentElement : node)?.closest?.(sectionsShown) ?? null;
        function paged() {
            const root = document.documentElement;
            const article = root.classList.contains("two-pages") && document.getElementById("main-content");
            if (!article) return null;
            const content = document.getElementById("mdpress-leaves") ?? article;
            const style = getComputedStyle(root);
            const size = name => parseFloat(style.getPropertyValue(name));
            const tall = size("--page-tall");
            const wide = size("--page-column") + size("--page-gap");
            return { content, box: content.getBoundingClientRect(), tall, wide, spread: Math.round(content.scrollLeft / wide / 2) };
        }
        function columnOf(pages, { left }) {
            return Math.floor((left - pages.box.left + pages.content.scrollLeft) / pages.wide + .1);
        }
        // The first and the last pair of pages with text of a section on them.
        function spreadsOf(pages, section) {
            const blocks = Array.from(section.children).filter(block =>
                !block.matches(".page-nav, .page-foot, .mdpress-selection-backdrop, .reader-bookmark-slot, script, style, template, [hidden]"));
            const shown = block => block.getClientRects().length;
            const first = blocks.find(shown);
            const last = blocks.reverse().find(shown);
            if (!first) return { first: 0, last: 0 };
            return { first: Math.floor(columnOf(pages, first.getClientRects()[0]) / 2),
                     last: Math.floor(columnOf(pages, Array.from(last.getClientRects()).at(-1)) / 2) };
        }
        // Shows a pair of pages, and lets the page know at once: it hears of
        // a scroll only when the next frame is drawn.
        function showSpread(pages, spread) {
            pages.content.scrollLeft = spread * 2 * pages.wide;
            pages.content.dispatchEvent(new Event("scroll"));
        }
        """#

    static let script = WKUserScript(source: #"""
        (() => {
            \#(facingPages)
            const headings = "#main-content :is(h1, h2, h3, h4, h5, h6)[id]";
            const passages = "#main-content :is(p, pre, figcaption, li:not(:has(li, p, pre)))";
            const graphemes = new Intl.Segmenter();
            let session;
            let timer;
            let search;
            let searchBlock;
            let editBlocks = "p, li, pre, blockquote, th, td, dt, dd, figcaption, h1, h2, h3, h4, h5, h6";
            let editDelay = 0;
            let pendingEdit;
            let manuscriptLinkHint;
            const readingInset = () => (document.querySelector(".page-header")?.offsetHeight ?? 0) + 12;
            const main = () => document.getElementById("main-content");
            // Two facing pages are columns that move sideways. Here they are
            // taken as if each stood below the one before, from the first with
            // text of the section, so a place means the same as on the
            // scrolling page, which shows that section alone.
            function maxScroll(section = main()) {
                const pages = paged();
                if (!pages) return document.scrollingElement.scrollHeight - window.innerHeight;
                const { first, last } = spreadsOf(pages, section);
                return (last - first) * 2 * pages.tall;
            }
            function scrolled(section = main()) {
                const pages = paged();
                return pages ? (pages.spread - spreadsOf(pages, section).first) * 2 * pages.tall : window.scrollY;
            }
            // The page makes the section with the focus the one being read.
            function enterSection(node) {
                const section = sectionOf(node);
                if (section && section !== main()) node.dispatchEvent(new FocusEvent("focusin", { bubbles: true }));
                return !!section && section === main();
            }
            // Where an element or a range is, from the top of the window.
            function boundsOf(target) {
                const pages = paged();
                const boxes = pages && target.getClientRects();
                if (!boxes?.length) return target.getBoundingClientRect();
                const topOf = box => (columnOf(pages, box) - pages.spread * 2) * pages.tall + box.top - pages.box.top + readingInset();
                const last = boxes[boxes.length - 1];
                const top = topOf(boxes[0]);
                const bottom = topOf(last) + last.height;
                return { top, bottom, height: bottom - top };
            }

            function excerpt(text) {
                const compact = text.trim().replace(/\s+/g, " ");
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
                const blocks = Array.from(document.querySelectorAll(passages))
                    .map(block => ({ bounds: boundsOf(block), text: passageText(block) }))
                    .filter(({ bounds, text }) => bounds.height > 0 && text);
                const counts = new Map();
                for (const { text } of blocks) counts.set(text, (counts.get(text) ?? 0) + 1);
                const reading = blocks.findIndex(({ bounds }) => bounds.bottom > inset);
                const current = blocks[reading];
                const position = {};
                if (current && current.bounds.top <= inset + 72 && current.bounds.top < window.innerHeight &&
                    counts.get(current.text) === 1) {
                    position.passage = current.text;
                    position.passageOffset = inset - current.bounds.top;
                }
                // The passage being read is often the one being rewritten, or
                // a picture stands in its place. The ones around it still
                // tell where the page was.
                const middle = reading < 0 ? blocks.length : reading;
                position.nearby = blocks
                    .map(({ bounds, text }, index) => ({ text, offset: inset - bounds.top, distance: Math.abs(index - middle) }))
                    .filter(({ text }) => counts.get(text) === 1 && text !== position.passage)
                    .sort((a, b) => a.distance - b.distance).slice(0, 6)
                    .map(({ text, offset }) => ({ text, offset }));
                return position;
            }

            function sectionTitle(heading) {
                const inline = heading?.querySelector(":scope > .mdpress-inline-edit");
                if (inline) return excerpt(inline.dataset.savedText ?? "");
                // The permalink mark and a generated number are not in the Markdown.
                return excerpt(Array.from(heading?.childNodes ?? [])
                    .filter(node => !node.classList?.contains("header-anchor") && !node.classList?.contains("heading-number"))
                    .map(node => node.textContent).join(""));
            }

            // The place in the section being read, or in another one shown.
            function capture(includePassage = false, section = main()) {
                const chapter = section?.querySelector("[data-reader-chapter]");
                if (!session || !chapter) return null;
                const scroll = Math.max(0, scrolled(section));
                const inset = readingInset();
                let anchor;
                // An id that two sections share is put aside in one of them.
                for (const heading of section.querySelectorAll(":is(h1, h2, h3, h4, h5, h6):is([id], [data-held-id])")) {
                    const top = boundsOf(heading).top;
                    if (top > inset) break;
                    anchor = { heading, top };
                }
                const extent = maxScroll(section);
                return {
                    session,
                    url: location.href,
                    chapter: chapter.dataset.readerChapter,
                    chapterTitle: chapter.dataset.readerTitle,
                    anchor: anchor ? anchor.heading.id || anchor.heading.dataset.heldId : null,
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

            const notEditable = "a, button, input, select, textarea, summary, nav, [contenteditable], [role='button'], [role='link'], .page-properties, .build-meta, .heading-number";
            const notSelectable = "button, input, select, textarea, summary, nav, [contenteditable], [role='button'], .page-properties, .build-meta, .heading-number";
            const renderedLink = "a[href]:not(.header-anchor, .footnote-ref, .footnote-backref, [download])";

            function manuscriptLink(target) {
                if (!manuscriptLinkHint || target.closest?.(notSelectable + ", aside")) return null;
                const link = target.closest?.(renderedLink);
                return sectionOf(link?.closest("[data-mdpress-inline]")) && link.textContent.trim() ? link : null;
            }

            function followLink(href) {
                // Use the reader's main frame and its normal navigation and draft handling.
                const link = document.createElement("a");
                link.href = href;
                link.target = "_self";
                link.click();
            }

            function handleLinkClick(event) {
                if (!manuscriptLinkHint || !event.isTrusted || event.defaultPrevented || event.button !== 0 ||
                    event.detail === 0 || event.altKey || event.ctrlKey || event.shiftKey) return;
                const link = manuscriptLink(event.target);
                if (link) {
                    if (!event.metaKey) editAtClick(event, link);
                    else if (event.detail === 1) followLink(link.href);
                    event.preventDefault();
                } else if (event.metaKey && event.detail === 1) {
                    const active = event.target.closest?.(":is(.mdpress-inline-edit [contenteditable='true'], .mdpress-table-open) [data-link-target]");
                    const position = active && capture();
                    if (position) {
                        event.preventDefault();
                        window.webkit.messageHandlers.mdpressReadingPosition.postMessage({
                            ...position, inlineLink: active.dataset.linkTarget
                        });
                    }
                }
            }

            // The passage around a point in the text, for the editor to find
            // in the Markdown source.
            function editAt(block, node, offset) {
                const article = block?.closest("#main-content");
                const source = article?.querySelector(":scope > [data-reader-source]")?.dataset.readerSource;
                if (!source || node?.nodeType !== Node.TEXT_NODE || !block.contains(node)) return null;
                const start = Math.max(0, offset - 80);
                const end = Math.min(node.length, offset + 80);
                // Keep the snippet and adjacent context valid at UTF-16 boundaries.
                const snippet = node.data.slice(start, end);
                const text = snippet.replace(/^[\uDC00-\uDFFF]|[\uD800-\uDBFF]$/g, "");
                if (!text.trim()) return null;
                const from = start + (snippet.startsWith(text) ? 0 : 1);
                const range = document.createRange();
                range.selectNodeContents(block);
                range.setEnd(node, from);
                // A generated heading number is not in the Markdown.
                const number = block.querySelector(":scope > .heading-number");
                const written = number && range.comparePoint(number, 0) === 0
                    ? range.toString().replace(number.textContent, "").replace(/^(#?)\s+/, "$1") : range.toString();
                const before = written.slice(-64).replace(/^[\uDC00-\uDFFF]/, "");
                range.selectNodeContents(block);
                range.setStart(node, from + text.length);
                const after = range.toString().slice(0, 64).replace(/[\uD800-\uDBFF]$/, "");
                const position = capture();
                if (!position) return null;
                return { edit: { source, heading: headingBefore(article, block), text, before, after, offset: offset - from }, position };
            }

            function headingBefore(article, block) {
                let heading = null;
                for (const candidate of article.querySelectorAll(headings)) {
                    if (candidate.contains(block) || (candidate.compareDocumentPosition(block) & Node.DOCUMENT_POSITION_FOLLOWING)) {
                        heading = candidate.id;
                    } else {
                        break;
                    }
                }
                return heading;
            }

            // An empty table cell, or the room beside its text, has no text to
            // aim at either. The table opens with the caret in that cell.
            function editCell(cell) {
                const table = cell.closest("table[data-mdpress-inline]");
                const article = table?.closest("#main-content");
                const source = article?.querySelector(":scope > [data-reader-source]")?.dataset.readerSource;
                const text = table?.textContent.trim().split("\n")[0].trim().slice(0, 80);
                const position = source && text && capture();
                return position ? { edit: { source, heading: headingBefore(article, table), text, before: "", after: "", offset: 0 }, position } : null;
            }

            // A Mermaid diagram has no text to aim at: a click anywhere on it
            // edits its whole fence, which the block's range covers.
            function editDiagram(diagram) {
                // Saved a moment ago, its drawing still stands beside its editor.
                const block = diagram.closest(".mdpress-diagram-edit.is-drawn, [data-mdpress-inline], .mdpress-inline-edit")?.closest("[data-mdpress-inline]");
                const article = block?.closest("#main-content");
                const source = article?.querySelector(":scope > [data-reader-source]")?.dataset.readerSource;
                if (!source || diagram.closest(".mdpress-inline-edit:not(.is-drawn)") || !block.matches("[data-mdpress-inline]")) return null;
                const position = capture();
                if (!position) return null;
                return { edit: { source, heading: headingBefore(article, block), text: "mermaid", before: "", after: "", offset: 0 }, position };
            }

            function openEdit(block, node, request, offset, hit = null) {
                if (window.__mdpressInlineChoose?.(block, node, request.edit, offset, request.position, null, null, hit)) return;
                window.webkit.messageHandlers.mdpressReadingPosition.postMessage({
                    ...request.position, edit: request.edit
                });
            }

            function editAtClick(event, link = null) {
                if (!editDelay || !event.isTrusted || event.defaultPrevented || event.button !== 0 || event.detail !== 1 ||
                    event.metaKey || event.ctrlKey || event.shiftKey || event.altKey ||
                    window.getSelection()?.isCollapsed === false) return;
                const target = event.target;
                // An open table takes the clicks in its cells itself.
                if (target.closest?.(".mdpress-table-open")) return;
                // A passage just saved shows its words read-only until the
                // page is rendered again. A click there edits it once more.
                const saved = target.closest?.(".mdpress-inline-edit .cm-content[contenteditable='false']");
                if (!link && !saved && target.closest?.(notEditable)) return;
                const diagram = target.closest?.(".mermaid-diagram, .mermaid");
                if (diagram) {
                    const request = editDiagram(diagram);
                    if (!request) return;
                    pendingEdit = setTimeout(() => {
                        if (window.getSelection()?.isCollapsed !== false) openEdit(diagram, diagram, request, 0);
                    }, editDelay);
                    return;
                }
                const block = target.closest?.(editBlocks);
                if (!block?.closest("#main-content")) return;
                const cell = !link && target.closest("th, td");
                const openCell = () => {
                    const request = cell && editCell(cell);
                    if (!request) return;
                    const hit = { cell: [cell.parentElement.rowIndex, cell.cellIndex] };
                    pendingEdit = setTimeout(() => {
                        if (window.getSelection()?.isCollapsed !== false) openEdit(cell, cell, request, 0, hit);
                    }, editDelay);
                };

                const caret = document.caretRangeFromPoint(event.clientX, event.clientY);
                const node = caret?.startContainer;
                if (node?.nodeType !== Node.TEXT_NODE || !target.contains(node)) return openCell();
                const offset = caret.startOffset;
                const textRange = caret.cloneRange();
                const segments = graphemes.segment(node.data);
                // Probe inside a surrogate pair rather than at its boundary in WebKit.
                const next = node.data.codePointAt(offset) > 0xffff ? offset + 1 : offset;
                const glyph = [offset - 1, next].map(index => segments.containing(index)).find(glyph => {
                    if (!glyph?.segment.trim()) return false;
                    textRange.setStart(node, glyph.index);
                    textRange.setEnd(node, glyph.index + glyph.segment.length);
                    return Array.from(textRange.getClientRects()).some(rect =>
                        rect.width > 0 && event.clientX >= rect.left && event.clientX <= rect.right &&
                        event.clientY >= rect.top && event.clientY <= rect.bottom);
                });
                if (!glyph) return openCell();
                const request = editAt(block, node, offset);
                if (!request) return;
                let hit = null;
                if (link || cell) {
                    textRange.selectNodeContents((link || cell).closest("[data-mdpress-inline]") ?? block);
                    textRange.setEnd(node, glyph.index);
                    hit = { text: glyph.segment, near: textRange.toString().replace(/\s/g, "").length,
                            after: offset >= glyph.index + glyph.segment.length };
                }
                // Recheck selection after the browser processes the click.
                pendingEdit = setTimeout(() => {
                    if (window.getSelection()?.isCollapsed !== false) openEdit(block, node, request, offset, hit);
                }, editDelay);
            }

            // The first and last characters a selection covers: a paragraph
            // selected whole by a triple click ends at the start of the next
            // one, which it does not cover.
            function selectedText(range) {
                const root = range.commonAncestorContainer;
                const walker = document.createTreeWalker(root.nodeType === Node.TEXT_NODE ? root.parentNode : root,
                    NodeFilter.SHOW_TEXT, {
                        acceptNode: node => node.parentElement?.closest(".header-anchor, .heading-number, [aria-hidden='true']")
                            ? NodeFilter.FILTER_REJECT : NodeFilter.FILTER_ACCEPT
                    });
                const nodes = [];
                for (let node = walker.nextNode(); node; node = walker.nextNode()) {
                    if (!range.intersectsNode(node)) continue;
                    const from = node === range.startContainer ? range.startOffset : 0;
                    const to = node === range.endContainer ? range.endOffset : node.length;
                    if (node.data.slice(from, to).trim()) nodes.push({ node, from, to });
                }
                return nodes;
            }

            // A selection across blocks edits their Markdown together, from
            // the start of the first to the end of the last, when every
            // selected word is in a paragraph, heading or list item and the
            // blocks are near enough to edit as one.
            function spanAcross(nodes, first, last) {
                if (!first.matches("p, span, li, h1, h2, h3, h4, h5, h6") || first.contains(last) || last.contains(first) ||
                    !(first.compareDocumentPosition(last) & Node.DOCUMENT_POSITION_FOLLOWING)) return null;
                const prose = new Set();
                for (const { node } of nodes) {
                    const block = node.parentElement.closest("[data-mdpress-inline]");
                    if (!block || node.parentElement.closest(notSelectable)) return null;
                    prose.add(block);
                }
                for (const block of prose) {
                    if (!block.matches("p, span, li, h1, h2, h3, h4, h5, h6") || block.querySelector("img, svg, math")) return null;
                }
                const [revision, from, length] = first.dataset.mdpressInline.split(":");
                const [lastRevision, lastFrom, lastLength] = last.dataset.mdpressInline.split(":");
                const start = Number(from);
                const end = Number(lastFrom) + Number(lastLength);
                if (revision !== lastRevision || !(end > start + Number(length)) || end - start > 8192) return null;
                return { marker: `${revision}:${start}:${end - start}`, last };
            }

            // Typing over text selected while reading replaces it, as in an
            // editor: the passage opens in place with the same text selected,
            // and mdPress hands it the key, so an input method composes as usual.
            // Space and Return count too: over a selection they replace it
            // rather than scrolling, as they would in an editor; so do Cut
            // and Paste.
            function typeOverSelection(event) {
                const key = event.key;
                const command = event.metaKey && !event.altKey && (key === "x" || key === "v");
                if (!editDelay || !event.isTrusted || event.defaultPrevented || event.isComposing ||
                    event.metaKey && !command || event.ctrlKey || !(command || key === "Backspace" || key === "Delete" ||
                    key === " " || key === "Enter" || ([...key].length === 1 && key.trim()))) return;
                if (window.__mdpressTranslation?.selected()) return;
                const selection = window.getSelection();
                if (!selection?.rangeCount || selection.isCollapsed) return;
                const range = selection.getRangeAt(0);
                const element = node => node.nodeType === Node.TEXT_NODE ? node.parentElement : node;
                const nodes = selectedText(range);
                if (!nodes.length) return;
                const { node, from: offset } = nodes[0];
                const block = node.parentElement.closest(editBlocks);
                const lastBlock = nodes.at(-1).node.parentElement.closest(editBlocks);
                // The reader can have turned to another section since.
                if (block && sectionOf(block) === sectionOf(lastBlock)) enterSection(block);
                if (!block?.closest("#main-content") || !lastBlock || node.parentElement.closest(notSelectable)) return;
                let span = null;
                if (lastBlock !== block) {
                    const first = node.parentElement.closest("[data-mdpress-inline]");
                    const last = nodes.at(-1).node.parentElement.closest("[data-mdpress-inline]");
                    if (!first || !last || first.closest("#main-content") !== last.closest("#main-content")) return;
                    if (first === last || !(span = spanAcross(nodes, first, last))) return;
                } else if (element(range.commonAncestorContainer)?.closest(notSelectable)) {
                    return;
                }
                const request = editAt(block, node, offset);
                if (!request) return;
                const text = nodes.map(({ node, from, to }) => node.data.slice(from, to)).join("");
                const preceding = document.createRange();
                preceding.selectNodeContents(block);
                preceding.setEnd(node, offset);
                const replace = { text, near: preceding.toString().replace(/\s+/g, "").length };
                if (!window.__mdpressInlineChoose?.(block, node, request.edit, offset, request.position, replace, span)) return;
                event.preventDefault();
                event.stopImmediatePropagation();
            }

            function textsIn(block) {
                const walker = document.createTreeWalker(block, NodeFilter.SHOW_TEXT, {
                    acceptNode: node => !node.data.trim() || node.parentElement.closest(".header-anchor, .heading-number, [aria-hidden='true']")
                        ? NodeFilter.FILTER_REJECT : NodeFilter.FILTER_ACCEPT
                });
                const texts = [];
                for (let node = walker.nextNode(); node; node = walker.nextNode()) texts.push(node);
                return texts;
            }

            // Opens the paragraphs from a block to the last of the span as one passage.
            window.__mdpressEditJoined = (block, span) => {
                const node = textsIn(block).at(-1);
                const request = node && enterSection(block) && editAt(block, node, node.length);
                return !!request && !!window.__mdpressInlineChoose?.(block, node, request.edit, node.length, request.position, null, span);
            };

            // Moves editing on from a passage to the block before or after
            // it, the caret at its end or start, or for Up and Down as near
            // as its lines allow to where the caret was across the page.
            window.__mdpressEditAdjacent = (from, forward, x) => {
                const article = sectionOf(from);
                if (!article) return false;
                // Facing pages go on into the next section of the chapter.
                const pages = paged();
                const page = pages?.content ?? article;
                const blocks = Array.from(page.querySelectorAll("[data-mdpress-inline]")).filter(block =>
                    !block.contains(from) && !from.contains(block) && !block.closest(".mdpress-inline-edit") &&
                    block.getClientRects().length &&
                    !!(from.compareDocumentPosition(block) & Node.DOCUMENT_POSITION_FOLLOWING) === forward);
                if (!forward) blocks.reverse();
                for (const block of blocks) {
                    const texts = textsIn(block);
                    if (!texts.length) continue;
                    let node = forward ? texts[0] : texts.at(-1);
                    let offset = forward ? 0 : node.length;
                    // Where the page scrolls sideways, the caret goes with it.
                    const scrolled = page.scrollLeft;
                    block.scrollIntoView({ block: "nearest" });
                    const startX = x === undefined ? undefined : x + scrolled - page.scrollLeft;
                    if (x !== undefined) {
                        const lines = document.createRange();
                        lines.selectNodeContents(block);
                        const rects = Array.from(lines.getClientRects()).filter(rect => rect.width > 0);
                        const line = forward ? rects[0] : rects.at(-1);
                        // The next block may be on another page, beside this one.
                        const column = at => pages ? Math.floor((at - pages.box.left) / pages.wide) * pages.wide : 0;
                        const caret = line && document.caretRangeFromPoint(startX - column(startX) + column(line.left + 1), line.top + line.height / 2);
                        if (caret && texts.includes(caret.startContainer)) {
                            node = caret.startContainer;
                            offset = caret.startOffset;
                        }
                    }
                    if (!enterSection(block)) return false;
                    const request = editAt(node.parentElement.closest(editBlocks) ?? block, node, offset);
                    if (!request) continue;
                    return !!window.__mdpressInlineChoose?.(block, node, request.edit, offset, request.position);
                }
                return false;
            };

            function scheduleReport() {
                if (session && timer === undefined) timer = setTimeout(report, 200);
            }

            // Pictures load when they come near the window. Those without a
            // size on the page have no height before that. A place measured without them is too far up, and
            // WebKit then moves the page again as each one arrives above it:
            // the reader ended up near the bottom. Returns a promise while
            // some are still to load, and null when the page is settled.
            function picturesLoaded() {
                const waiting = Array.from(document.querySelectorAll("#main-content img"))
                    .filter(image => !image.complete && !(image.hasAttribute("width") && image.hasAttribute("height")) &&
                        image.getClientRects().length);
                if (!waiting.length) return null;
                return Promise.race([
                    Promise.all(waiting.map(image => new Promise(resolve => {
                        image.addEventListener("load", resolve, { once: true });
                        image.addEventListener("error", resolve, { once: true });
                        image.loading = "eager";
                    }))),
                    new Promise(resolve => setTimeout(resolve, 800))
                ]);
            }

            // Facing pages opened with one section get the rest of its chapter
            // a moment later, and the page keeps the reader's place in it only
            // if they have not moved. Returns null when there is no more.
            function chapterJoined() {
                const pages = paged();
                const files = pages && main().querySelector(":scope > [data-reader-sections]");
                if (!files || pages.content.querySelectorAll(":scope > .content").length > 1) return null;
                return Promise.race([
                    // Laid out right after this.
                    new Promise(resolve => document.addEventListener("mdpress-chapter", () => setTimeout(resolve), { once: true })),
                    new Promise(resolve => setTimeout(resolve, 400))
                ]);
            }

            // Runs show once the page has its final layout, unless a later
            // call takes over first.
            let showing = 0;
            function whenSettled(show, first = false) {
                // A new chapter is laid out no further than its first screens
                // until those have been drawn.
                document.querySelector(".page-rest")?.classList.remove("page-rest");
                const turn = ++showing;
                const loaded = [first ? chapterJoined() : null, picturesLoaded()].filter(Boolean);
                return loaded.length ? Promise.all(loaded).then(() => turn === showing && show()) : show();
            }

            function restore(saved) {
                const inset = readingInset();
                const block = saved.passage && uniquePassage(saved.passage);
                const bounds = block && boundsOf(block);
                const anchor = saved.anchor && document.getElementById(saved.anchor);
                let nearby;
                if (!(bounds?.height > 0)) {
                    for (const { text, offset } of saved.nearby ?? []) {
                        const passage = uniquePassage(text);
                        const place = passage && boundsOf(passage);
                        if (place?.height > 0) { nearby = place.top + offset; break; }
                    }
                }
                let top = saved.offset;
                if (bounds && bounds.height > 0 && saved.passageOffset !== undefined) {
                    top = scrolled() + bounds.top - inset + Math.min(saved.passageOffset, bounds.height - 1);
                } else if (nearby !== undefined) {
                    top = scrolled() + nearby - inset;
                } else if (anchor?.matches(`${headings}, #main-content dt[id]`)) {
                    top += scrolled() + boundsOf(anchor).top - inset;
                } else if ((saved.anchor || saved.passage) && saved.fraction !== undefined) {
                    top = Math.max(0, maxScroll()) * saved.fraction;
                }
                scrollTo(top);
            }

            function scrollTo(top) {
                const pages = paged();
                if (pages) {
                    const { first, last } = spreadsOf(pages, main());
                    showSpread(pages, Math.max(first, Math.min(last, first + Math.floor(top / (2 * pages.tall) + .01))));
                    return;
                }
                const style = document.documentElement.style;
                const behavior = style.scrollBehavior;
                style.scrollBehavior = "auto";
                window.scrollTo(0, top);
                style.scrollBehavior = behavior;
            }

            function searchText(value) {
                return value.normalize("NFKD").replace(/\p{M}/gu, "").toLocaleLowerCase().replace(/\s+/g, " ");
            }

            function textRange(block, text, occurrence) {
                const walker = document.createTreeWalker(block, NodeFilter.SHOW_TEXT, {
                    acceptNode: node => node.parentElement.closest(".header-anchor, .heading-number, [aria-hidden='true']")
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
                if (!searchBlock && !CSS.highlights?.has("mdpress-folder-result")) return;
                searchBlock?.removeAttribute("data-mdpress-search-target");
                searchBlock = undefined;
                CSS.highlights?.delete("mdpress-folder-result");
                document.dispatchEvent(new Event("mdpress-folder-result"));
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
                // Opens the block if the page shows only its beginning.
                best.block.dispatchEvent(new Event("mdpress-reveal", { bubbles: true }));

                if (!document.getElementById("mdpress-folder-result-style")) {
                    const style = document.createElement("style");
                    style.id = "mdpress-folder-result-style";
                    style.textContent = "[data-mdpress-search-target] { outline: 2px solid var(--reader-mark-line, #a67f23); outline-offset: 3px; }"
                        + " ::highlight(mdpress-folder-result) { \#(ReaderLook.findCSS) }";
                    document.head.append(style);
                }
                const range = textRange(best.block, hit.text, best.occurrence);
                const bounds = boundsOf(range ?? best.block);
                if (range && CSS.highlights && typeof Highlight === "function") {
                    CSS.highlights.set("mdpress-folder-result", new Highlight(range));
                } else {
                    searchBlock = best.block;
                    searchBlock.setAttribute("data-mdpress-search-target", "");
                }
                scrollTo(scrolled() + bounds.top - readingInset() - (paged() ? 0 : 8));
                // WebKit's other script world can see an outdated highlight
                // registry. The text nodes and numeric UIEvent offsets cross
                // that boundary, unlike a Range in CustomEvent.detail.
                if (range) {
                    range.startContainer.dispatchEvent(new UIEvent("mdpress-folder-start", { bubbles: true, detail: range.startOffset }));
                    range.endContainer.dispatchEvent(new UIEvent("mdpress-folder-result", { bubbles: true, detail: range.endOffset }));
                } else {
                    document.dispatchEvent(new Event("mdpress-folder-result"));
                }
                return true;
            }

            window.__mdpressCapturePosition = capture;
            window.__mdpressBounds = boundsOf;
            window.__mdpressShowBounds = bounds => {
                if (!paged()) return false;
                scrollTo(scrolled() + bounds.top - readingInset());
                return true;
            };
            window.__mdpressStartPosition = (id, saved, hit, clickDelay = 0, inline = null) => {
                const first = !session;
                search = { id, hit };
                window.__mdpressConfigureInline?.(inline);
                manuscriptLinkHint = inline?.linkHint;
                const show = () => {
                    if (saved) restore(saved);
                    if (search.id === id && search.hit) revealSearch(search.hit);
                    session = id;
                    editDelay = clickDelay;
                    return report();
                };
                return saved || hit ? whenSettled(show, first) : show();
            };
            // The page can swap its text for another chapter's instead of
            // loading it. The app says beforehand what a page it loads is told
            // afterwards, so the new text appears at the reader's place.
            let turn;
            let turned;
            window.__mdpressPrepareTurn = (address, ...start) => { turn = { path: new URL(address).pathname, start }; };
            window.__mdpressTurned = () => turned;
            document.addEventListener("reader-page-change", event => {
                // A reader who turned into the next section of the chapter is
                // on the same page still, with nothing to restore.
                if (event.detail?.beside || turn?.path !== location.pathname) return scheduleReport();
                const [id, saved, hit, ...settings] = turn.start;
                turn = undefined;
                clearTimeout(pendingEdit);
                clearTimeout(timer);
                timer = undefined;
                clearSearch();
                if (!saved && !hit) scrollTo(0);
                turned = window.__mdpressStartPosition(id, saved, hit, ...settings);
                // The page itself goes to a new chapter's start or to a link's
                // target, unless the reader's place is already shown.
                if ((saved || hit) && !(turned instanceof Promise)) event.preventDefault();
            });
            window.__mdpressFollowInlineLink = (id, href) => {
                if (session === id) followLink(href);
            };
            window.__mdpressJumpPosition = (id, saved) => {
                if (session !== id) return false;
                clearSearch();
                return whenSettled(() => {
                    restore(saved);
                    return report();
                });
            };
            window.__mdpressRevealSearch = (id, hit) => {
                if (search?.id !== id) return false;
                // A chapter can still be waiting for its pictures. Replace or
                // cancel the pending hit without cancelling position restoration.
                search.hit = hit;
                if (session !== id) return true;
                if (!hit) { clearSearch(); return true; }
                return whenSettled(() => search.hit === hit && revealSearch(hit) && report());
            };
            window.addEventListener("scroll", scheduleReport, { passive: true });
            // Facing pages may still be on their way when they say they turned.
            document.addEventListener("scroll", event => {
                if (event.target === paged()?.content) scheduleReport();
            }, { passive: true, capture: true });
            // While an editor has focus, WebKit offers a press to the input
            // method before the page. A quick tap's release can then arrive
            // first, and no click follows that pair: the late press is the click.
            let earlyRelease = null;
            document.addEventListener("mousedown", event => {
                if (!event.isTrusted) return;
                clearTimeout(pendingEdit);
                const release = earlyRelease;
                earlyRelease = null;
                if (event.button !== 0 || !release || release.timeStamp < event.timeStamp ||
                    release.timeStamp - event.timeStamp > 1000 ||
                    Math.abs(release.clientX - event.clientX) > 4 || Math.abs(release.clientY - event.clientY) > 4) return;
                // Words of a translation are not the book's: only a link in them acts.
                const path = event.composedPath();
                if (path.some(node => node.classList?.contains("translation"))) { path[0].click?.(); return; }
                const click = {
                    isTrusted: true, defaultPrevented: false, button: 0, detail: event.detail, target: event.target,
                    clientX: event.clientX, clientY: event.clientY, metaKey: event.metaKey, ctrlKey: event.ctrlKey,
                    shiftKey: event.shiftKey, altKey: event.altKey, preventDefault() { this.defaultPrevented = true; }
                };
                handleLinkClick(click);
                editAtClick(click);
                // Chapter links, buttons and the page's own controls still act on the tap.
                if (!click.defaultPrevented) event.target.click?.();
            }, true);
            document.addEventListener("mouseup", event => {
                if (event.isTrusted && event.button === 0) earlyRelease = event;
            }, true);
            // A release that became a click belongs to that click, not to a later press.
            document.addEventListener("click", event => { if (event.isTrusted) earlyRelease = null; }, true);
            document.addEventListener("click", handleLinkClick, true);
            document.addEventListener("click", event => editAtClick(event));
            document.addEventListener("mouseover", event => {
                const link = manuscriptLink(event.target);
                if (link && !link.title) link.title = manuscriptLinkHint;
            });
            window.addEventListener("keydown", typeOverSelection, true);
            window.addEventListener("pagehide", report);
            document.addEventListener("visibilitychange", () => {
                if (document.visibilityState === "hidden") report();
            });
        })()
        """#, injectionTime: .atDocumentEnd, forMainFrameOnly: true, in: world)

    static func restorationArguments(_ position: ReadingPosition?) -> Any {
        guard let position else { return NSNull() }
        var values: [String: Any] = ["offset": position.offset]
        if let anchor = position.anchor { values["anchor"] = anchor }
        if let fraction = position.fraction { values["fraction"] = fraction }
        if let passage = position.passage, let offset = position.passageOffset {
            values["passage"] = passage
            values["passageOffset"] = offset
        }
        if let nearby = position.nearby { values["nearby"] = nearby.map { ["text": $0.text, "offset": $0.offset] as [String: Any] } }
        return values
    }

    static func searchArguments(_ request: FolderSearchRequest?) -> Any {
        guard let hit = request?.hit else { return NSNull() }
        return ["text": hit.text, "before": hit.before, "after": hit.after]
    }
}

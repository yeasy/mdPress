import AppKit
import PDFKit
import WebKit

/// What the engine asks for when it prints a book. Lengths are in points.
struct PrintJob {
    let output: URL
    let paper: CGSize
    let margins: Insets
    let header: String
    let footer: String
    let headerFooter: Bool
    let skipFirstHeaderFooter: Bool
    let outline: Bool

    init(_ job: [String: Any]) throws {
        guard let output = job["output"] as? String, !output.isEmpty else { throw HelperError("The print job names no output file.") }
        let number = { (key: String) in CGFloat((job[key] as? NSNumber)?.doubleValue ?? 0) }
        self.output = URL(fileURLWithPath: output)
        paper = CGSize(width: number("paperWidth"), height: number("paperHeight"))
        guard paper.width > 72, paper.height > 72 else { throw HelperError("The print job's paper size is too small.") }
        margins = Insets(top: number("marginTop"), right: number("marginRight"),
                         bottom: number("marginBottom"), left: number("marginLeft"))
        header = job["header"] as? String ?? ""
        footer = job["footer"] as? String ?? ""
        headerFooter = job["headerFooter"] as? Bool ?? false
        skipFirstHeaderFooter = job["skipFirstHeaderFooter"] as? Bool ?? false
        outline = job["outline"] as? Bool ?? true
    }
}

struct Insets: Equatable {
    var top: CGFloat, right: CGFloat, bottom: CGFloat, left: CGFloat

    /// These insets with the sides values gives, which come in points.
    func merged(_ values: Any?) -> Insets {
        guard let values = values as? [String: Any] else { return self }
        let side = { (key: String, current: CGFloat) in (values[key] as? NSNumber).map { CGFloat($0.doubleValue) } ?? current }
        return Insets(top: side("top", top), right: side("right", right), bottom: side("bottom", bottom), left: side("left", left))
    }
}

/// Prints the loaded page to a PDF that reads like the one Chrome prints:
/// the same page boxes and type size, links that work, the book's running
/// head and folio, and a report of where each heading and anchor landed,
/// from which the engine writes the bookmarks and the table of contents'
/// page numbers.
///
/// WebKit prints the page without links, bookmarks or running heads and
/// honors none of the @page rule, so this builds them from two prints. The
/// first carries a tiny marker at every heading, anchor and link; finding the
/// markers in the printed text tells which page and where each one landed.
/// The second, identical but for the markers, is the one kept.
@MainActor
struct BookPrinter {
    let view: WKWebView
    let window: NSWindow
    let job: PrintJob

    /// WebKit lays a printed page out 1.25 CSS pixels to the point, Chrome
    /// 4/3 (96 to the inch); zooming the page by the ratio prints the same
    /// type size and line breaks Chrome does.
    static let zoom: CGFloat = 0.75 * 1.25

    func run() async throws -> String {
        _ = try await view.evaluateJavaScript(Self.script + ";true", in: nil, contentWorld: .defaultClient)
        let layout = try json(await call("return JSON.stringify(__mdpressPrint.layout())"))
        let margins = job.margins.merged(layout["page"])
        let firstMargins = margins.merged(layout["first"])
        let cover = layout["cover"] as? Bool == true && firstMargins != margins
        var warnings: [String] = []

        try await call("__mdpressPrint.zoom(\(Self.zoom))")
        var coverPages: PDFDocument?
        if cover {
            // A cover is printed to the edge of the sheet, inside margins of
            // its own, and the rest of the book inside the book's.
            try await call("__mdpressPrint.onlyCover()")
            coverPages = try await printPages(firstMargins)
            try await call("__mdpressPrint.withoutCover()")
        }
        try await layOut(width: (job.paper.width - margins.left - margins.right) * 1.25)
        try await call("__mdpressPrint.keepWithNext(\((job.paper.height - margins.top - margins.bottom) / 0.75))")
        let plan = try json(await call("return JSON.stringify(__mdpressPrint.mark())"))
        let marked = try await printPages(margins)
        try await call("__mdpressPrint.unmark()")
        let body = try await printPages(margins)
        try await call("__mdpressPrint.restore()")

        var places = markers(in: marked)
        if marked.pageCount != body.pageCount {
            warnings.append("The PDF has no links or bookmarks: its two prints came out \(marked.pageCount) and \(body.pageCount) pages long.")
            places = [:]
        }
        let offset = coverPages?.pageCount ?? 0
        let links = pageLinks(in: body, plan: plan, places: places)
        try await compose(cover: coverPages, body: body, links: links, title: view.title ?? "",
                          margins: margins, firstMargins: firstMargins)

        var pages: [String: Int] = [:]
        for case let anchor as [Any] in plan["anchors"] as? [Any] ?? [] {
            guard anchor.count == 2, let mark = anchor[0] as? Int, let id = anchor[1] as? String,
                  let place = places[mark], pages[id] == nil else { continue }
            pages[id] = place.page + offset + 1
        }
        let report: [String: Any] = [
            "pages": pages, "pageCount": offset + body.pageCount, "warnings": warnings,
            "links": links.reduce(0) { $0 + $1.internalLinks.count + $1.urls.count },
            "markers": places.count, "marked": (plan["anchors"] as? [Any])?.count ?? 0,
            "outline": job.outline ? outline(plan: plan, places: places, offset: offset) : [],
        ]
        let data = try JSONSerialization.data(withJSONObject: report)
        return String(decoding: data, as: UTF8.self)
    }

    // MARK: Printing

    @discardableResult
    private func call(_ js: String) async throws -> Any? {
        try await view.callAsyncJavaScript(js, contentWorld: .defaultClient)
    }

    private func json(_ value: Any?) throws -> [String: Any] {
        guard let text = value as? String, let data = text.data(using: .utf8),
              let object = try JSONSerialization.jsonObject(with: data) as? [String: Any] else {
            throw HelperError("The page answered with something that is not JSON.")
        }
        return object
    }

    /// Lays the page out at the printed column's width, so what the page
    /// measures is what will be printed.
    private func layOut(width: CGFloat) async throws {
        view.setFrameSize(NSSize(width: width.rounded(), height: view.frame.height))
        for _ in 0..<100 {
            if let current = try await call("return window.innerWidth") as? NSNumber,
               abs(CGFloat(current.doubleValue) - width.rounded()) < 1 {
                return
            }
            try await Task.sleep(nanoseconds: 10_000_000)
        }
    }

    /// Prints the page inside margins. WebKit takes every page's margins
    /// from the @page rule of the first page, the cover's edge-to-edge one
    /// in a book, and ignores the print settings' when there is a rule, so a
    /// rule of its own decides them.
    private func printPages(_ margins: Insets) async throws -> PDFDocument {
        try await call("__mdpressPrint.margins(\(margins.top), \(margins.right), \(margins.bottom), \(margins.left))")
        return try await Self.printPages(of: view, in: window, paper: job.paper, margins: margins)
    }

    static func printPages(of view: WKWebView, in window: NSWindow, paper: CGSize, margins: Insets) async throws -> PDFDocument {
        let file = FileManager.default.temporaryDirectory.appendingPathComponent("mdpress-print-\(UUID().uuidString).pdf")
        defer { try? FileManager.default.removeItem(at: file) }
        let info = NSPrintInfo()
        info.paperSize = paper
        info.topMargin = margins.top
        info.rightMargin = margins.right
        info.bottomMargin = margins.bottom
        info.leftMargin = margins.left
        info.horizontalPagination = .fit
        info.verticalPagination = .automatic
        info.isHorizontallyCentered = false
        info.isVerticallyCentered = false
        info.jobDisposition = .save
        info.dictionary()[NSPrintInfo.AttributeKey.jobSavingURL] = file
        let operation = view.printOperation(with: info)
        operation.showsPrintPanel = false
        operation.showsProgressPanel = false
        operation.view?.frame = view.bounds
        let printed = await withCheckedContinuation { continuation in
            let done = PrintDone(continuation)
            operation.runModal(for: window, delegate: done, didRun: #selector(PrintDone.printOperationDidRun(_:success:contextInfo:)),
                               contextInfo: nil)
        }
        guard printed, let data = try? Data(contentsOf: file), let document = PDFDocument(data: data) else {
            throw HelperError("WebKit could not print the page.")
        }
        return document
    }

    // MARK: Finishing

    /// Where each marker landed: its page in the marked print and the top
    /// left of its text.
    private func markers(in document: PDFDocument) -> [Int: (page: Int, point: CGPoint)] {
        guard let pattern = try? NSRegularExpression(pattern: "MDPK([0-9]+)Q") else { return [:] }
        var places: [Int: (page: Int, point: CGPoint)] = [:]
        for index in 0..<document.pageCount {
            guard let page = document.page(at: index), let text = page.string else { continue }
            let range = NSRange(text.startIndex..., in: text)
            for match in pattern.matches(in: text, range: range) {
                guard let number = Range(match.range(at: 1), in: text).flatMap({ Int(text[$0]) }),
                      places[number] == nil,
                      let selection = page.selection(for: match.range) else { continue }
                let bounds = selection.bounds(for: page)
                places[number] = (index, CGPoint(x: bounds.minX, y: bounds.maxY))
            }
        }
        return places
    }

    /// The finished pages: the cover, then the book, each under its running
    /// head and folio.
    private func compose(cover: PDFDocument?, body: PDFDocument, links: [PageLinks], title: String,
                         margins: Insets, firstMargins: Insets) async throws {
        var pages: [PDFPage] = []
        for document in [cover, body].compactMap({ $0 }) {
            pages += (0..<document.pageCount).compactMap { document.page(at: $0) }
        }
        var bands: PDFDocument?
        if job.headerFooter && !(job.header.isEmpty && job.footer.isEmpty) {
            bands = try await RunningHeads(paper: job.paper, header: job.header, footer: job.footer, title: title,
                                           count: pages.count, skipFirst: job.skipFirstHeaderFooter).render()
        }
        let data = NSMutableData()
        var box = CGRect(origin: .zero, size: job.paper)
        guard let consumer = CGDataConsumer(data: data as CFMutableData),
              let context = CGContext(consumer: consumer, mediaBox: &box, nil) else {
            throw HelperError("Core Graphics could not start a PDF.")
        }
        for (index, page) in pages.enumerated() {
            var pageBox = page.bounds(for: .mediaBox)
            context.beginPage(mediaBox: &pageBox)
            if let ref = page.pageRef { context.drawPDFPage(ref) }
            // Like Chrome, the running head and folio are drawn in the page's
            // top and bottom margins and nowhere else.
            if let bands, index < bands.pageCount, let ref = bands.page(at: index)?.pageRef {
                let inset = cover != nil && index < (cover?.pageCount ?? 0) ? firstMargins : margins
                context.saveGState()
                context.clip(to: [
                    CGRect(x: 0, y: pageBox.maxY - inset.top, width: pageBox.width, height: inset.top),
                    CGRect(x: 0, y: pageBox.minY, width: pageBox.width, height: inset.bottom),
                ])
                context.drawPDFPage(ref)
                context.restoreGState()
            }
            let bodyIndex = index - (cover?.pageCount ?? 0)
            if links.indices.contains(bodyIndex) {
                links[bodyIndex].draw(in: context)
            }
            context.endPage()
        }
        context.closePDF()
        try (data as Data).write(to: job.output)
    }

    // Emit links in the same pass as the page artwork. A PDFKit rewrite
    // can serialize a destination as a name instead of a page reference.
    private struct PageLinks {
        var destinations: [Int: CGPoint] = [:]
        var internalLinks: [(CGRect, Int)] = []
        var urls: [(CGRect, URL)] = []

        func draw(in context: CGContext) {
            for (mark, point) in destinations {
                context.addDestination(String(mark) as CFString, at: point)
            }
            for (area, mark) in internalLinks {
                context.setDestination(String(mark) as CFString, for: area)
            }
            for (area, url) in urls {
                context.setURL(url as CFURL, for: area)
            }
        }
    }

    private func pageLinks(in body: PDFDocument, plan: [String: Any], places: [Int: (page: Int, point: CGPoint)]) -> [PageLinks] {
        var result = Array(repeating: PageLinks(), count: body.pageCount)
        // The scale from the page's CSS pixels to points, from two markers a
        // known distance apart.
        guard let calibration = plan["calibration"] as? [NSNumber], calibration.count == 4,
              let left = places[calibration[0].intValue], let right = places[calibration[1].intValue],
              left.page == right.page, calibration[3].doubleValue != calibration[2].doubleValue else { return result }
        let scale = (right.point.x - left.point.x) / CGFloat(calibration[3].doubleValue - calibration[2].doubleValue)
        guard scale > 0.1, scale < 4 else { return result }

        var marksByID: [String: Int] = [:]
        for case let anchor as [Any] in plan["anchors"] as? [Any] ?? [] {
            if anchor.count == 2, let mark = anchor[0] as? Int, let id = anchor[1] as? String, marksByID[id] == nil {
                marksByID[id] = mark
            }
        }
        for case let link as [Any] in plan["links"] as? [Any] ?? [] {
            guard link.count == 6, let mark = link[0] as? Int, let kind = link[1] as? String, let target = link[2] as? String,
                  let markX = (link[3] as? NSNumber)?.doubleValue, let markY = (link[4] as? NSNumber)?.doubleValue,
                  let rects = link[5] as? [[NSNumber]], let place = places[mark],
                  let page = body.page(at: place.page) else { continue }
            let targetMark = marksByID[target]
            if kind == "internal" {
                guard let targetMark, let dest = places[targetMark], result.indices.contains(dest.page) else { continue }
                result[dest.page].destinations[targetMark] = CGPoint(x: dest.point.x, y: dest.point.y + 4)
            }
            let pageBounds = page.bounds(for: .mediaBox)
            for rect in rects where rect.count == 4 {
                let x = place.point.x + (CGFloat(rect[0].doubleValue) - markX) * scale
                let top = place.point.y - (CGFloat(rect[1].doubleValue) - markY) * scale
                let area = CGRect(x: x, y: top - CGFloat(rect[3].doubleValue) * scale,
                                  width: CGFloat(rect[2].doubleValue) * scale, height: CGFloat(rect[3].doubleValue) * scale)
                    .intersection(pageBounds)
                guard !area.isNull, area.width > 0.5, area.height > 0.5 else { continue }
                if kind == "internal", let targetMark {
                    result[place.page].internalLinks.append((area, targetMark))
                } else if let url = URL(string: target) {
                    result[place.page].urls.append((area, url))
                }
            }
        }
        return result
    }

    /// The headings, for the engine to write the PDF's bookmarks from:
    /// PDFKit leaves an outline out of the file it writes.
    private func outline(plan: [String: Any], places: [Int: (page: Int, point: CGPoint)], offset: Int) -> [[Any]] {
        var items: [[Any]] = []
        for case let heading as [Any] in plan["headings"] as? [Any] ?? [] {
            guard heading.count == 3, let mark = heading[0] as? Int, let level = heading[1] as? Int,
                  let label = heading[2] as? String, !label.isEmpty, let place = places[mark] else { continue }
            items.append([label, level, place.page + offset + 1, Double(place.point.x), Double(place.point.y + 4)])
        }
        return items
    }

    // MARK: The page's side

    private static let script = #"""
    window.__mdpressPrint = (() => {
      const saved = [];
      let marks = [];
      const set = (element, property, value) => {
        saved.push([element, property, element.style.getPropertyValue(property), element.style.getPropertyPriority(property)]);
        element.style.setProperty(property, value, 'important');
      };
      const restoreStyles = () => {
        for (const [element, property, value, priority] of saved.reverse()) {
          if (value) element.style.setProperty(property, value, priority);
          else element.style.removeProperty(property);
        }
        saved.length = 0;
      };
      const points = (value) => {
        value = String(value || '').trim();
        if (!value || value === 'auto' || value.endsWith('%')) return null;
        const probe = document.createElement('div');
        probe.style.cssText = 'position:absolute;visibility:hidden;height:0;width:' + value;
        document.documentElement.appendChild(probe);
        const width = probe.getBoundingClientRect().width;
        probe.remove();
        return Number.isFinite(width) ? width * 0.75 : null;
      };
      const cover = () => document.querySelector('.cover-page');
      const shown = (element) => element.getClientRects().length > 0;
      const blocks = /^(IMG|INPUT|BR|HR|VIDEO|AUDIO|CANVAS|IFRAME|OBJECT|EMBED|SELECT|TEXTAREA|TABLE|THEAD|TBODY|TFOOT|TR|COLGROUP|COL|svg)$/;
      let zoomStyle = null, pageStyle = null;
      const groups = [];
      return {
        layout() {
          const page = {}, first = {};
          const visit = (rules) => {
            for (const rule of rules) {
              if (rule instanceof CSSPageRule) {
                const selector = rule.selectorText.trim();
                const target = selector === '' ? page : selector === ':first' ? first : null;
                if (!target) continue;
                for (const side of ['top', 'right', 'bottom', 'left']) {
                  const value = points(rule.style.getPropertyValue('margin-' + side));
                  if (value !== null) target[side] = value;
                }
              } else if (rule instanceof CSSMediaRule) {
                if (matchMedia(rule.media.mediaText).matches) visit(rule.cssRules);
              } else if (rule.cssRules && !(rule instanceof CSSStyleRule)) {
                visit(rule.cssRules);
              }
            }
          };
          for (const sheet of document.styleSheets) {
            try { visit(sheet.cssRules); } catch (error) {}
          }
          return { page, first, cover: !!cover() };
        },
        zoom(factor) {
          zoomStyle = document.createElement('style');
          zoomStyle.textContent = 'html { zoom: ' + factor + ' !important; }';
          document.documentElement.appendChild(zoomStyle);
        },
        margins(top, right, bottom, left) {
          if (!pageStyle) {
            pageStyle = document.createElement('style');
            document.documentElement.appendChild(pageStyle);
          }
          const box = 'margin: ' + [top, right, bottom, left].map((side) => side + 'pt').join(' ') + ' !important;';
          pageStyle.textContent = '@page { ' + box + ' } @page :first { ' + box + ' }';
        },
        onlyCover() {
          const sheet = cover();
          for (let node = sheet; node && node.parentElement; node = node.parentElement) {
            for (const sibling of node.parentElement.children) {
              if (sibling !== node && sibling !== zoomStyle && sibling !== pageStyle && sibling.tagName !== 'HEAD') {
                set(sibling, 'display', 'none');
              }
            }
          }
          // WebKit resolves vh against the offscreen window, not the paper.
          for (const box of [document.documentElement, document.body, sheet]) set(box, 'height', '100%');
          set(sheet, 'page-break-after', 'auto');
          set(sheet, 'break-after', 'auto');
        },
        withoutCover() {
          restoreStyles();
          set(cover(), 'display', 'none');
        },
        // WebKit does not keep an element marked break-after: avoid, a
        // heading, on the page of what follows it, so each is grouped with
        // the next element in a block that avoids breaking inside, unless
        // the next is too tall to move to a fresh page.
        keepWithNext(pageHeight) {
          const avoids = (element) => /avoid/.test(getComputedStyle(element).breakAfter || '') ||
            /avoid/.test(getComputedStyle(element).pageBreakAfter || '');
          const flows = (element) => {
            const style = getComputedStyle(element);
            return style.display !== 'none' && style.position !== 'absolute' && style.position !== 'fixed' &&
              style.float === 'none' && !/^(inline|table-row|table-cell|list-item|contents)/.test(style.display);
          };
          const candidates = [...document.body.querySelectorAll('*')].filter((element) =>
            !element.closest('svg') && element.parentElement && !/^(TABLE|THEAD|TBODY|TR|UL|OL|DL)$/.test(element.parentElement.tagName) &&
            avoids(element) && flows(element));
          const grouped = new Set();
          for (const first of candidates) {
            if (grouped.has(first)) continue;
            const members = [first];
            let height = first.getBoundingClientRect().height;
            let last = first;
            while (avoids(last) && last.nextElementSibling && flows(last.nextElementSibling)) {
              const next = last.nextElementSibling;
              height += next.getBoundingClientRect().height;
              members.push(next);
              last = next;
            }
            if (members.length < 2 || height > pageHeight / 2) continue;
            const group = document.createElement('div');
            group.style.cssText = 'break-inside: avoid; page-break-inside: avoid;';
            first.before(group);
            group.append(...members);
            members.forEach((member) => grouped.add(member));
            groups.push(group);
          }
        },
        mark() {
          const style = 'position:absolute;margin:0;padding:0;border:0;font:2px/1 Helvetica,Arial,sans-serif;' +
            'color:rgba(0,0,0,0.02);background:none;white-space:nowrap;letter-spacing:0;word-spacing:0;' +
            'text-indent:0;text-transform:none;text-decoration:none;text-shadow:none;opacity:1;visibility:visible;' +
            'pointer-events:none;width:auto;height:auto;';
          const byElement = new Map();
          const make = (extra) => {
            const mark = document.createElement('span');
            mark.setAttribute('aria-hidden', 'true');
            mark.style.cssText = style + (extra || '');
            mark.textContent = 'MDPK' + marks.length + 'Q';
            marks.push(mark);
            return mark;
          };
          const place = (element) => {
            if (byElement.has(element)) return byElement.get(element);
            const number = marks.length;
            const mark = make();
            if (blocks.test(element.tagName)) element.before(mark); else element.prepend(mark);
            byElement.set(element, number);
            return number;
          };
          const inDrawing = (element) => element.tagName !== 'svg' && element.closest('svg') !== null;
          const text = (element) => (element.innerText || element.textContent || '').replace(/\s+/g, ' ').trim();

          const headings = [...document.querySelectorAll('h1,h2,h3,h4,h5,h6')]
            .filter((element) => shown(element) && !inDrawing(element))
            .map((element) => [element, Number(element.getAttribute('aria-level')) || Number(element.tagName[1]), text(element)]);
          const anchors = [...document.querySelectorAll('[id]')]
            .filter((element) => !inDrawing(element) && shown(element));
          const here = location.href.split('#')[0];
          const links = [];
          for (const link of document.querySelectorAll('a[href]')) {
            if (inDrawing(link) || !shown(link)) continue;
            const href = link.getAttribute('href') || '';
            let kind = null, target = null;
            if (href.startsWith('#')) {
              kind = 'internal';
              try { target = decodeURIComponent(href.slice(1)); } catch (error) { target = href.slice(1); }
            } else if (link.href.split('#')[0] === here && link.hash) {
              kind = 'internal';
              try { target = decodeURIComponent(link.hash.slice(1)); } catch (error) { target = link.hash.slice(1); }
            } else if (/^(https?|mailto|tel|ftp):$/.test(link.protocol) && link.origin !== location.origin) {
              kind = 'external';
              target = link.href;
            }
            if (kind && target) links.push([link, kind, target]);
          }

          const left = make('top:0;left:0;'), right = make('top:0;left:400px;');
          document.body.append(left, right);
          const headingMarks = headings.map(([element, level, label]) => [place(element), level, label]);
          const anchorMarks = anchors.map((element) => [place(element), element.id]);
          const linkMarks = links.map(([link, kind, target]) => [place(link), kind, target, link]);

          // Everything is measured after every marker is in, in one layout.
          const leftAt = left.getBoundingClientRect().left, rightAt = right.getBoundingClientRect().left;
          return {
            calibration: [0, 1, leftAt, rightAt],
            headings: headingMarks,
            anchors: anchorMarks,
            links: linkMarks.map(([number, kind, target, link]) => {
              const at = marks[number].getBoundingClientRect();
              const rects = [...link.getClientRects()]
                .filter((rect) => rect.width > 0 && rect.height > 0)
                .map((rect) => [rect.left, rect.top, rect.width, rect.height]);
              return [number, kind, target, at.left, at.top, rects];
            }),
          };
        },
        unmark() {
          for (const mark of marks) mark.remove();
          marks = [];
        },
        restore() {
          this.unmark();
          for (const group of groups.reverse()) group.replaceWith(...group.childNodes);
          groups.length = 0;
          restoreStyles();
          for (const style of [zoomStyle, pageStyle]) if (style) style.remove();
          zoomStyle = pageStyle = null;
        },
      };
    })();
    """#
}

/// The running head and folio, printed as pages of their own to lay over
/// the book's: Chrome draws them from templates in which elements of the
/// classes pageNumber, totalPages, title and date show those values.
@MainActor
struct RunningHeads {
    let paper: CGSize
    let header: String
    let footer: String
    let title: String
    let count: Int
    let skipFirst: Bool

    func render() async throws -> PDFDocument {
        let configuration = WKWebViewConfiguration()
        configuration.websiteDataStore = .nonPersistent()
        WebKitHelper.setPrintsBackgrounds(configuration.preferences, false)
        let view = WKWebView(frame: NSRect(x: 0, y: 0, width: paper.width * 1.25, height: 800), configuration: configuration)
        let window = NSWindow(contentRect: view.frame, styleMask: .borderless, backing: .buffered, defer: false)
        window.contentView = view
        window.setFrameOrigin(NSPoint(x: -20000, y: -20000))
        let navigation = PageLoad()
        view.navigationDelegate = navigation
        // Reserve the footer inset outside each sheet. A full-height box
        // can round past the page boundary and add a blank page on A5.
        let width = paper.width / 0.75, height = paper.height / 0.75
        let html = """
        <!doctype html><html><head><meta charset="utf-8"><style>
        html { zoom: \(BookPrinter.zoom); }
        body { margin: 0; }
        .mdpress-sheet { position: relative; overflow: hidden; width: \(width)px; height: calc(\(height)px - 0.4cm); page-break-after: always; break-after: page; }
        .mdpress-sheet:last-child { page-break-after: auto; break-after: auto; }
        .mdpress-band { position: absolute; left: 0; right: 0; display: flex; box-sizing: border-box; }
        .mdpress-head { top: 0; padding-top: 0.4cm; align-items: flex-start; }
        .mdpress-foot { bottom: 0; align-items: flex-end; }
        </style></head><body></body></html>
        """
        guard await navigation.load(view, html: html) else { throw HelperError("WebKit could not open the running heads.") }
        _ = try await view.callAsyncJavaScript("""
            const date = new Date().toLocaleDateString();
            for (let index = 0; index < count; index++) {
              const sheet = document.createElement('div');
              sheet.className = 'mdpress-sheet';
              if (!(skipFirst && index === 0)) {
                for (const [name, template] of [['mdpress-head', header], ['mdpress-foot', footer]]) {
                  const band = document.createElement('div');
                  band.className = 'mdpress-band ' + name;
                  band.innerHTML = template;
                  for (const element of band.querySelectorAll('.pageNumber')) element.textContent = String(index + 1);
                  for (const element of band.querySelectorAll('.totalPages')) element.textContent = String(count);
                  for (const element of band.querySelectorAll('.title')) element.textContent = title;
                  for (const element of band.querySelectorAll('.date')) element.textContent = date;
                  for (const element of band.querySelectorAll('.url')) element.textContent = '';
                  sheet.append(band);
                }
              }
              document.body.append(sheet);
            }
            await document.fonts.ready;
            return true;
            """, arguments: ["count": count, "skipFirst": skipFirst, "header": header, "footer": footer, "title": title],
            contentWorld: .defaultClient)
        let document = try await BookPrinter.printPages(of: view, in: window, paper: paper, margins: Insets(top: 0, right: 0, bottom: 0, left: 0))
        guard document.pageCount == count else {
            throw HelperError("The running heads came out \(document.pageCount) pages for \(count).")
        }
        return document
    }
}

/// Resumes a print's caller when AppKit reports the print done.
private final class PrintDone: NSObject {
    private var continuation: CheckedContinuation<Bool, Never>?
    private var keepAlive: PrintDone?

    init(_ continuation: CheckedContinuation<Bool, Never>) {
        self.continuation = continuation
        super.init()
        keepAlive = self
    }

    @objc func printOperationDidRun(_ operation: NSPrintOperation, success: Bool, contextInfo: UnsafeMutableRawPointer?) {
        continuation?.resume(returning: success)
        continuation = nil
        keepAlive = nil
    }
}

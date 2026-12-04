import Foundation

@main
struct MarkdownOutlineWorkflows {
    @MainActor
    static func main() throws {
        let lines = [
            "---", "title: Front matter", "## Metadata ignored", "---", "",
            "# **标题** {#main} ###", "", "👩‍💻正文", "", "多行标题", "下一行", "---", "",
            "````markdown", "## Fenced sample", "```", "# Still fenced", "````", "",
            "~~~md", "# Tilde sample", "~~~~", "",
            "    # Indented sample", "", "> # Quoted sample", "",
            "- List", "  ## Nested list sample", "",
            "<!--", "# Comment sample", "-->", "",
            "<script>", "# Raw HTML sample", "</script>", "",
            "   ### [链接](note.md) and [[Another|别名]]", "", "# ##", "", "## 重复", "", "## 重复",
        ]
        let text = lines.joined(separator: "\r\n")
        let outline = NativeMarkdownHeadings.extract(text, documentID: "Fixture.md", version: 17)
        precondition(outline.documentID == "Fixture.md" && outline.version == 17 && !outline.isPartial)
        precondition(outline.headings.map(\.title) == ["标题", "多行标题 下一行", "链接 and 别名", "重复", "重复"],
                     "Unexpected outline: \(outline.headings.map(\.title))")
        precondition(outline.headings.map(\.level) == [1, 2, 3, 2, 2])
        let locations = ["# **标题**", "多行标题", "   ### [链接]", "## 重复"]
        for (heading, prefix) in zip(outline.headings, locations) {
            precondition(heading.offset == (text as NSString).range(of: prefix).location)
            precondition(heading.version == 17)
        }
        let smallest = outline.headings[0]
        let last = outline.headings[4]
        precondition(MarkdownOutline.precedingHeading(in: outline.headings, at: smallest.offset - 1) == nil)
        precondition(MarkdownOutline.precedingHeading(in: outline.headings, at: last.offset - 1) == outline.headings[3])
        precondition(outline.updatingPosition(last.offset).currentHeading == last)
        precondition(outline.updatingPosition(nil).currentHeading == nil)

        let many = (0...MarkdownOutline.headingLimit).map { "## Heading \($0)" }.joined(separator: "\n")
        let limited = NativeMarkdownHeadings.extract(many, documentID: "Long.md", version: 1)
        precondition(limited.isPartial && limited.headings.count == MarkdownOutline.headingLimit)
        let eofMetadata = NativeMarkdownHeadings.extract("---\ntitle: Fixture\n---", documentID: "Empty.md", version: 1)
        precondition(eofMetadata.headings.isEmpty)

        verifyFloatingOutlinePlacement()
        verifyWideEditorMargin()
        verifyOutlineResizing()
        verifyDragRelease()
    }

    private static func verifyFloatingOutlinePlacement() {
        let workspace = CGSize(width: 1_280, height: 640)
        let gutter = MarkdownOutlinePlacement.gutter(for: workspace.width)
        let placement = MarkdownOutlinePlacement(size: workspace, gutter: gutter, headingCount: 30)
        let initial = placement.insets(at: .zero)
        precondition(MarkdownOutlinePlacement.gutter(for: 699) == 0)
        precondition(MarkdownOutlinePlacement.gutter(for: 700) == 240)
        precondition(MarkdownOutlinePlacement.gutter(for: 900) == 270)
        precondition(gutter == 320 && MarkdownOutlinePlacement.gutter(for: 1_920) == gutter)
        precondition(placement.height == 480, "Long outlines should use most of the available height.")

        let moved = placement.position(after: CGSize(width: -60, height: 110), from: .zero)
        precondition(placement.insets(at: moved).trailing == initial.trailing + 60)
        precondition(placement.insets(at: moved).top == initial.top + 110)
        precondition(placement.position(after: .zero, from: moved) == moved)
        precondition(placement.position(after: CGSize(width: 900, height: -900), from: moved) == .zero)

        let bottomLeft = placement.position(after: CGSize(width: -900, height: 900), from: moved)
        let end = placement.insets(at: bottomLeft)
        precondition(end.trailing + placement.width == gutter - initial.trailing)
        precondition(end.top + placement.height == workspace.height - initial.top)

        let narrowWorkspace = CGSize(width: 714, height: 640)
        let narrowGutter = MarkdownOutlinePlacement.gutter(for: narrowWorkspace.width)
        let narrow = MarkdownOutlinePlacement(size: narrowWorkspace, gutter: narrowGutter, headingCount: 30)
        precondition(narrowGutter > 0 && narrowGutter < gutter)
        precondition(narrow.position(after: CGSize(width: -32, height: 0), from: .zero).width == 32,
                     "Leave room for horizontal dragging even when the gutter is at its narrowest.")
        let fromClampedEdge = narrow.position(after: CGSize(width: 10, height: 0), from: bottomLeft)
        precondition(fromClampedEdge.width == narrow.insets(at: bottomLeft).trailing - initial.trailing - 10)

        let compact = MarkdownOutlinePlacement(size: CGSize(width: 180, height: 210), gutter: 0, headingCount: 30)
        precondition(compact.width + 2 * initial.trailing == 180)
        precondition(compact.insets(at: moved).top + compact.height + initial.top == 210)
        precondition(compact.position(after: CGSize(width: 90, height: 90), from: moved) == moved)

        let shortOutline = MarkdownOutlinePlacement(size: workspace, gutter: gutter, headingCount: 2)
        precondition(shortOutline.height < placement.height)
        precondition(shortOutline.insets(at: moved) == placement.insets(at: moved))
    }

    private static func verifyWideEditorMargin() {
        let workspace = CGSize(width: 1_900, height: 800)
        let gutter = MarkdownOutlinePlacement.gutter(for: workspace.width)
        let editor = MarkdownEditorLayout(viewportWidth: 1_580, textRight: 1_340)
        let placement = MarkdownOutlinePlacement(size: workspace, gutter: gutter, headingCount: 30,
                                                 editorLayout: editor)
        let left = CGSize(width: -2_000, height: 0)
        let moved = placement.position(after: left, from: .zero)
        let expectedLeftEdge = editor.textRight + 12
        precondition(workspace.width - placement.insets(at: moved).trailing - placement.width == expectedLeftEdge,
                     "A wide window must allow the outline to move up to the text column.")

        let initial = MarkdownOutlineFrame(position: CGSize(width: 40, height: 0))
        let resized = placement.resized(by: left, from: initial)
        let trailing = placement.insets(at: initial.position).trailing
        precondition(resized.position == initial.position && resized.size.width == workspace.width - trailing - expectedLeftEdge,
                     "Moving and resizing must stop at the same left edge.")

        let narrowWorkspace = CGSize(width: 1_400, height: workspace.height)
        let narrow = MarkdownOutlinePlacement(size: narrowWorkspace, gutter: gutter, headingCount: 30,
                                              preferredSize: resized.size, editorLayout: editor)
        precondition(narrow.insets(at: resized.position).trailing + narrow.width == gutter - 12,
                     "After shrinking, a saved outline must fit without relying on outdated editor measurements.")
    }

    private static func verifyOutlineResizing() {
        let workspace = CGSize(width: 1_280, height: 640)
        let gutter = MarkdownOutlinePlacement.gutter(for: workspace.width)
        let placement = MarkdownOutlinePlacement(size: workspace, gutter: gutter, headingCount: 30)
        let initial = MarkdownOutlineFrame(position: CGSize(width: 42, height: 60))
        let expanded = placement.resized(by: CGSize(width: -900, height: 900), from: initial)
        precondition(expanded.position == initial.position)
        precondition(expanded.size == CGSize(width: 254, height: 556))
        let restored = MarkdownOutlinePlacement(size: workspace, gutter: gutter, headingCount: 3,
                                                preferredSize: expanded.size)
        precondition(restored.width == expanded.size.width && restored.height == expanded.size.height)
        precondition(restored.insets(at: expanded.position) == placement.insets(at: initial.position))

        let shrunk = restored.resized(by: CGSize(width: 900, height: -900), from: expanded)
        precondition(shrunk.size == CGSize(width: 144, height: 96) && shrunk.position == initial.position)
        let taller = placement.resized(by: CGSize(width: 0, height: 50), from: initial)
        precondition(taller.size == CGSize(width: 0, height: 530), "A vertical drag should keep automatic width.")

        let compact = MarkdownOutlinePlacement(size: CGSize(width: 500, height: 420), gutter: 0,
                                               headingCount: 30, preferredSize: expanded.size)
        let compactSize = compact.resized(by: CGSize(width: -900, height: 900), from: expanded)
        precondition(compact.width == 254 && compact.height == 396)
        precondition(compact.insets(at: expanded.position) == compact.insets(at: .zero))
        precondition(compactSize.position == initial.position && compactSize.size == CGSize(width: 296, height: 556),
                     "A horizontal resize in a compact window should preserve the saved height and position.")
    }

    @MainActor
    private static func verifyDragRelease() {
        let placement = MarkdownOutlinePlacement(size: CGSize(width: 1_280, height: 640),
                                                 gutter: MarkdownOutlinePlacement.gutter(for: 1_280), headingCount: 30)
        let saved = MarkdownOutlineFrame(position: CGSize(width: 10, height: 20))
        let drag = MarkdownOutlineDrag()
        func move(_ frame: MarkdownOutlineFrame, by translation: CGSize) -> MarkdownOutlineFrame {
            MarkdownOutlineFrame(position: placement.position(after: translation, from: frame.position), size: frame.size)
        }
        drag.update(from: saved) { move($0, by: CGSize(width: -10, height: 20)) }
        precondition(drag.frame?.position == CGSize(width: 20, height: 40))
        let translation = CGSize(width: -40, height: 60)
        drag.update(from: saved) { move($0, by: translation) }
        let dropped = MarkdownOutlineFrame(position: CGSize(width: 50, height: 80))
        precondition(drag.frame == dropped)
        precondition(drag.finish(from: saved) { move($0, by: translation) } == dropped)

        // Scene storage may notify SwiftUI separately for the horizontal and vertical bindings.
        drag.didSave(MarkdownOutlineFrame(position: CGSize(width: dropped.position.width, height: saved.position.height)))
        drag.cancel() // A completed gesture also resets its SwiftUI gesture state.
        precondition(drag.frame == dropped, "The outline must hold its dropped frame until the vertical offset is stored.")
        drag.didSave(dropped)
        precondition(drag.frame == nil)

        drag.update(from: dropped) { move($0, by: CGSize(width: -900, height: 900)) }
        precondition(drag.frame?.position == CGSize(width: 80, height: 136))
        drag.cancel()
        precondition(drag.frame == nil, "Cancelling a drag restores the previously saved position.")

        let resize = CGSize(width: -16, height: 20)
        drag.update(from: dropped) { placement.resized(by: resize, from: $0) }
        let resized = drag.finish(from: dropped) { placement.resized(by: resize, from: $0) }
        precondition(resized?.size == CGSize(width: 232, height: 500))
        drag.didSave(MarkdownOutlineFrame(position: dropped.position, size: CGSize(width: 232, height: 0)))
        drag.cancel()
        precondition(drag.frame == resized, "The outline must keep its resized frame until both dimensions are stored.")
        drag.didSave(resized!)
        precondition(drag.frame == nil)
    }
}

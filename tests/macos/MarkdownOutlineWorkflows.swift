import Foundation

@main
struct MarkdownOutlineWorkflows {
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
    }

    private static func verifyFloatingOutlinePlacement() {
        let workspace = CGSize(width: 1_280, height: 640)
        let gutter = MarkdownOutlinePlacement.gutter(for: workspace.width)
        let placement = MarkdownOutlinePlacement(size: workspace, gutter: gutter, headingCount: 30)
        let initial = placement.insets(at: .zero)
        precondition(MarkdownOutlinePlacement.gutter(for: 680) == 0)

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
}

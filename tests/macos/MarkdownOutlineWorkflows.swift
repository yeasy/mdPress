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
        let workspace = CGSize(width: 714, height: 640)
        let gutter = MarkdownOutlinePlacement.gutter(for: workspace.width)
        let placement = MarkdownOutlinePlacement(size: workspace, headingCount: 30)
        precondition(gutter >= placement.width + placement.rightInset)
        precondition(MarkdownOutlinePlacement.gutter(for: 680) == 0)

        let moved = placement.position(after: 110, from: 0)
        precondition(placement.topInset(at: 0, translation: 110) == placement.topInset(at: moved))
        precondition(placement.position(after: -900, from: moved) == 0)
        let bottom = placement.position(after: 900, from: moved)
        precondition(placement.topInset(at: bottom) + placement.height == workspace.height - placement.rightInset)
        precondition(placement.position(after: -20, from: bottom + 90) == bottom - 20)

        let resized = MarkdownOutlinePlacement(size: CGSize(width: 180, height: 210), headingCount: 30)
        precondition(resized.width + 2 * resized.rightInset == 180)
        precondition(resized.topInset(at: moved) + resized.height + resized.rightInset == 210)
        precondition(resized.position(after: 90, from: moved) == moved)

        let shortOutline = MarkdownOutlinePlacement(size: workspace, headingCount: 2)
        precondition(shortOutline.height < placement.height)
        precondition(shortOutline.topInset(at: moved) == placement.topInset(at: moved))
    }
}

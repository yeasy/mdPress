import SwiftUI

struct ExportPreflightView: View {
    let report: ExportPreflight?
    let details: String?
    let pending: Bool
    let retry: () -> Void
    let openIssue: (PublishIssueLocation) -> Void
    let canOpen: (PublishIssueLocation) -> Bool

    var body: some View {
        VStack(alignment: .leading, spacing: 8) {
            HStack {
                Text(words("Publish Check", "发布检查"))
                    .font(.headline)
                    .accessibilityAddTraits(.isHeader)
                Spacer()
                Button(words("Check Again", "重新检查"), action: retry)
                    .disabled(pending)
            }
            if pending {
                ProgressView(words("Checking what will be exported…", "正在检查将要导出的内容…"))
                    .controlSize(.small)
            } else if let details {
                Label(words("Couldn’t complete the publish check.", "无法完成发布检查。"), systemImage: "exclamationmark.triangle")
                DisclosureGroup(words("Show Details", "查看详情")) {
                    ScrollView {
                        Text(details).textSelection(.enabled).frame(maxWidth: .infinity, alignment: .leading)
                    }
                    .frame(maxHeight: 84)
                }
            } else if let report {
                if report.pdfNeedsBrowser {
                    Label(words("PDF needs Chrome or Chromium.", "导出 PDF 需要 Chrome 或 Chromium。"),
                          systemImage: "exclamationmark.circle")
                        .fontWeight(.medium)
                    HStack(spacing: 12) {
                        Link(words("Get Chrome", "获取 Chrome"), destination: URL(string: "https://www.google.com/chrome/")!)
                        Text(words("Or clear PDF to export the other formats.", "也可取消勾选 PDF，继续导出其他格式。"))
                            .foregroundStyle(.secondary)
                    }
                }
                if report.isClear {
                    Label(words("No publishing issues found", "未发现发布问题"), systemImage: "checkmark.circle")
                } else if !report.issues.isEmpty {
                    issueList(report.issues)
                }
            }
        }
        .font(.callout)
    }

    private func issueList(_ issues: [PublishReport.Issue]) -> some View {
        let errors = issues.filter { $0.severity == "error" }.count
        let warnings = issues.count - errors
        return VStack(alignment: .leading, spacing: 6) {
            Text(words("\(errors) errors · \(warnings) warnings", "\(errors) 个错误 · \(warnings) 条警告"))
                .fontWeight(.semibold)
            ViewThatFits(in: .vertical) {
                issueRows(issues)
                ScrollView { issueRows(issues) }
            }
            .frame(maxHeight: 132)
        }
    }

    private func issueRows(_ issues: [PublishReport.Issue]) -> some View {
        VStack(alignment: .leading, spacing: 9) {
            ForEach(Array(issues.enumerated()), id: \.offset) { _, issue in
                HStack(alignment: .firstTextBaseline) {
                    Label(issue.summary, systemImage: issue.severity == "error" ? "exclamationmark.circle" : "exclamationmark.triangle")
                        .help(issue.message)
                    Spacer(minLength: 6)
                    if let location = issue.location {
                        if canOpen(location) {
                            Button(location.label) { openIssue(location) }
                                .buttonStyle(.link)
                                .help(words("Open \(location.label)", "打开 \(location.label)"))
                                .lineLimit(1)
                                .truncationMode(.middle)
                        } else {
                            Text(location.label).foregroundStyle(.secondary).lineLimit(1).truncationMode(.middle)
                                .help(location.label)
                        }
                    }
                }
            }
        }
        .frame(maxWidth: .infinity, alignment: .leading)
    }
}

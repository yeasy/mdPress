import Foundation
import UniformTypeIdentifiers

enum ReaderSelection {
    case project(ManuscriptSelection)
    case document(StandaloneDocument)
    case epub(URL)

    var identityURL: URL {
        switch self {
        case .project(let selection): selection.folder
        case .document(let document): document.url
        case .epub(let url): url
        }
    }

    var sourceURL: URL {
        if case .project(let selection) = self, let file = selection.file {
            return selection.folder.appendingPathComponent(file)
        }
        return identityURL
    }

    static let contentTypes: [UTType] = [
        .folder, UTType(importedAs: "net.daringfireball.markdown", conformingTo: .plainText),
        .pdf, .epub, .html, .plainText, .commaSeparatedText, .tabSeparatedText,
    ]

    init?(_ selectedURL: URL) {
        guard selectedURL.isFileURL else { return nil }
        let url = selectedURL.standardizedFileURL.resolvingSymlinksInPath()
        guard let values = try? url.resourceValues(forKeys: [.isDirectoryKey, .isRegularFileKey, .isPackageKey, .contentTypeKey]),
              values.isPackage != true else { return nil }
        if values.isDirectory == true {
            if !FolderProjectSnapshot.hasBookSource(in: url), let site = LocalHTMLDocument(siteDirectory: url) {
                self = .document(.html(site))
            } else if let selection = ManuscriptSelection(url) {
                self = .project(selection)
            } else {
                return nil
            }
        } else if values.isRegularFile == true {
            switch url.pathExtension.lowercased() {
            case "md", "markdown":
                guard let selection = ManuscriptSelection(url) else { return nil }
                self = .project(selection)
            case "pdf": self = .document(.pdf(url))
            case "txt", "text": self = .document(.text(url))
            case "csv", "tsv": self = .document(.table(url))
            case "htm", "html":
                guard let document = LocalHTMLDocument(page: url) else { return nil }
                self = .document(.html(document))
            case "epub": self = .epub(url)
            default:
                guard values.contentType?.conforms(to: .plainText) == true else { return nil }
                self = .document(.text(url))
            }
        } else {
            return nil
        }
    }
}

enum StandaloneDocument: Hashable, Sendable {
    case pdf(URL)
    case text(URL)
    case table(URL)
    case html(LocalHTMLDocument)

    var url: URL {
        switch self {
        case .pdf(let url), .text(let url), .table(let url): url
        case .html(let document): document.sourceURL
        }
    }

    var title: String { url.lastPathComponent }
}

package attachment

import "strings"

var mediaTypes = map[string]string{
	".csv":  "text/csv",
	".tsv":  "text/tab-separated-values",
	".txt":  "text/plain",
	".pdf":  "application/pdf",
	".zip":  "application/zip",
	".docx": "application/vnd.openxmlformats-officedocument.wordprocessingml.document",
	".xlsx": "application/vnd.openxmlformats-officedocument.spreadsheetml.sheet",
	".pptx": "application/vnd.openxmlformats-officedocument.presentationml.presentation",
	".odt":  "application/vnd.oasis.opendocument.text",
	".ods":  "application/vnd.oasis.opendocument.spreadsheet",
	".odp":  "application/vnd.oasis.opendocument.presentation",
}

// SupportsExtension reports whether a local link with this extension (including
// the leading dot) can be published as a document attachment.
func SupportsExtension(ext string) bool {
	_, ok := mediaTypes[strings.ToLower(ext)]
	return ok
}

// The chapter and page renderers own these links, even when a raw HTML
// anchor asks for a download. Do not treat a page as a packaged document.
func pageLink(ext string) bool {
	return ext == "" || ext == ".md" || ext == ".markdown" || webPageLink(ext)
}

func webPageLink(ext string) bool {
	return ext == ".html" || ext == ".htm" || ext == ".xhtml"
}

func navigationLink(ext string) bool {
	switch ext {
	case ".png", ".jpg", ".jpeg", ".gif", ".svg", ".avif", ".webp", ".css", ".js":
		return true
	}
	return pageLink(ext)
}

package output

import "encoding/json"

// Two facing pages read on from section to section, as a printed book does,
// and only a new chapter starts on a page of its own. The reader's script
// joins the pages of a chapter for that, and each page names them.

// maxChapterSections is the most pages that are laid out as one. A group of
// more is a shelf of documents, or a part, and takes too long to divide.
const maxChapterSections = 40

// chapterSections maps each page that shares its chapter with others to a JSON
// list of that chapter's pages, in reading order.
func chapterSections(chapters []SiteChapter) map[string]string {
	sections := map[string]string{}
	var walk func([]SiteChapter)
	walk = func(chapters []SiteChapter) {
		for _, ch := range chapters {
			if isPart(ch) {
				walk(ch.Children)
				continue
			}
			files := chapterFiles(ch, nil)
			if len(files) < 2 {
				continue
			}
			list, err := json.Marshal(files)
			if err != nil {
				continue
			}
			for _, file := range files {
				sections[file] = string(list)
			}
		}
	}
	walk(chapters)
	return sections
}

// isPart reports whether what stands below a page are chapters and not
// sections: most of them have pages of their own below them.
func isPart(ch SiteChapter) bool {
	groups := 0
	for _, child := range ch.Children {
		if len(child.Children) > 0 {
			groups++
		}
	}
	return groups*2 > len(ch.Children) || len(chapterFiles(ch, nil)) > maxChapterSections
}

func chapterFiles(ch SiteChapter, files []string) []string {
	if ch.Filename != "" {
		files = append(files, ch.Filename)
	}
	for _, child := range ch.Children {
		files = chapterFiles(child, files)
	}
	return files
}

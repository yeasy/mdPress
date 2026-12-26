package output

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"path/filepath"

	"github.com/yeasy/mdpress/pkg/utils"
)

// sharedContentsBytes is what sharing the menu has to save on each page. Every
// page of a book repeats its menu, which in a book of a thousand pages is
// most of the site: hundreds of megabytes of the same rows.
const sharedContentsBytes = 16 << 10

// writeContents writes the whole menu of a long book into one script and
// returns its path in the site, or "" when each page carries the whole menu.
// Pages then keep the branch that leads to them; the site script fills in the
// rest. It is a script rather than JSON because a book opened from disk
// cannot fetch a file, but can load a script.
func (g *SiteGenerator) writeContents(assets *assetExtractor) (string, error) {
	if g.ReadingPreview || g.readingShare || g.FullSidebar {
		return "", nil
	}
	// No page is active, so its links are relative to the site's root.
	menu := g.buildSidebar(g.Chapters, "")
	// A page repeats the top level of the menu, whose links have to work
	// without the script. Only what is below that can be left to it.
	if len(menu)-len(g.sidebarHTML(g.Chapters, "", true)) < sharedContentsBytes {
		return "", nil
	}
	data, err := json.Marshal(menu)
	if err != nil {
		return "", fmt.Errorf("failed to marshal the site menu: %w", err)
	}
	script := append([]byte("window.__mdpressContents = "), append(data, ";\n"...)...)
	sum := sha256.Sum256(script)
	name := "contents-" + hex.EncodeToString(sum[:8]) + ".js"
	dir := filepath.Join(assets.outputDir, siteAssetDir)
	if err := utils.EnsureDir(dir); err != nil {
		return "", fmt.Errorf("failed to create site asset directory: %w", err)
	}
	if err := assets.writeFile(filepath.Join(dir, name), script); err != nil {
		return "", fmt.Errorf("failed to write %s: %w", name, err)
	}
	return siteAssetDir + "/" + name, nil
}

// pageSidebar renders the menu for one page.
func (g *SiteGenerator) pageSidebar(activeFile string, shared bool) string {
	return g.sidebarHTML(g.Chapters, activeFile, shared)
}

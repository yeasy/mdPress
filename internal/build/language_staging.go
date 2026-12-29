package build

import (
	"context"
	"errors"
	"fmt"
	"io/fs"
	"log/slog"
	"os"
	"path/filepath"
	"slices"
	"strings"

	"github.com/yeasy/mdpress/internal/attachment"
	"github.com/yeasy/mdpress/internal/output"
	"github.com/yeasy/mdpress/pkg/utils"
)

func languageStaticDirs(variants []languageBuild) map[string]string {
	dirs := make(map[string]string, len(variants))
	for _, v := range variants {
		dirs[v.siteDir] = v.config.ResolvePath("static")
	}
	return dirs
}

// The language picker and paths retired by an overlay do not have a current
// edition to run SharedSiteIssue against. Check their downloads too.
func checkPickerDownloads(root string, variants []languageBuild, strict bool) error {
	if !needsCleanSite(variants[0].config, strict) {
		return nil
	}
	files, err := siteExports(root)
	if err != nil {
		return err
	}
	for _, file := range files {
		dir := filepath.Dir(filepath.Join(root, file))
		if !slices.ContainsFunc(variants, func(v languageBuild) bool { return v.siteDir == dir }) {
			return fmt.Errorf("%s: %s", file, sharedSiteWarning)
		}
	}
	return nil
}

// Check the whole tree at once: a file below en/ may have been written by
// either the root site's static/en/ or the English site's own static/.
func checkLanguageSites(variants []languageBuild, root string, staticDirs map[string]string) error {
	for _, v := range variants {
		if err := checkSiteLocation(root, v.config); err != nil {
			return err
		}
		if v.siteDir != root {
			if err := checkSiteLocation(v.siteDir, v.config); err != nil {
				return err
			}
		}
		if err := checkSiteDestinations(v.summary.Outputs, v.config); err != nil {
			return fmt.Errorf("language %s: %w", v.summary.Dir, err)
		}
	}
	return checkSiteSourcesWithStaticDirs(root, variants[0].config, staticDirs)
}

// The root language can replace the whole tree. Publish the languages,
// switchers, downloads and landing page together, after the last one succeeds.
func publishLanguageSites(ctx context.Context, variants []languageBuild, shared Resources, formats []string, root string, logger *slog.Logger) error {
	if err := utils.EnsureDir(filepath.Dir(root)); err != nil {
		return err
	}
	stage, err := NewSiteStaging(filepath.Dir(root), "mdpress-site-*.tmp")
	if err != nil {
		return err
	}
	defer stage.Discard(logger)
	staged := slices.Clone(variants)
	for i := range staged {
		v := &staged[i]
		rel, err := filepath.Rel(root, v.baseOutput)
		if err != nil || !filepath.IsLocal(rel) {
			return fmt.Errorf("language output %s must stay inside %s", v.baseOutput, root)
		}
		v.baseOutput = filepath.Join(stage.Site, rel)
		v.siteDir = filepath.Join(stage.Site, filepath.FromSlash(v.summary.Path))
		v.summary.Outputs = PredictedOutputPaths(v.baseOutput, v.siteDir, formats)
	}
	// Check originals against the actual destination even during staging.
	shared.siteRoot, shared.staged = root, true
	if err := renderLanguageBuilds(ctx, staged, shared, formats, stage.Site, logger, nil); err != nil {
		return err
	}
	staticDirs := languageStaticDirs(variants)
	if err := checkLanguageSites(variants, root, staticDirs); err != nil {
		return err
	}
	for _, v := range variants {
		if message, blocked := SharedSiteIssue(v.summary.Outputs, v.config, shared.Run.Delivery.Strict); blocked {
			return errors.New(message)
		}
	}
	clean := needsCleanSite(variants[0].config, shared.Run.Delivery.Strict)
	if err := keepLanguageExtras(root, stage.Site, staticDirs, clean); err != nil {
		return fmt.Errorf("preserve files in %s: %w", root, err)
	}
	if err := buildCanceled(ctx); err != nil {
		return err
	}
	return stage.Install(root)
}

type languageSiteOwner struct {
	dir, static string
	copies      map[string]bool
}

// A file absent from the new tree may be an omitted source. Older releases
// did not record every extension. Match either a fingerprint or the original
// bytes at the same static/ path, checking both parent and child sites.
func previousLanguageCopy(file string, sites []languageSiteOwner) (bool, error) {
	var conflict bool
	for _, site := range sites {
		rel, err := filepath.Rel(site.dir, file)
		if err != nil {
			return false, err
		}
		if output.IsSiteCopy(site.copies, file, rel, site.static) {
			return true, nil
		}
		if site.static == "" {
			continue
		}
		if _, err := os.Lstat(filepath.Join(site.static, rel)); errors.Is(err, fs.ErrNotExist) {
			continue
		} else if err != nil {
			return false, err
		}
		if output.IsSiteCopy(nil, file, rel, site.static) {
			return true, nil
		}
		conflict = true
	}
	if conflict {
		return false, fmt.Errorf("cannot verify the earlier copy of %s; choose an empty --output directory", file)
	}
	return false, nil
}

// Carry unrelated files into the finished tree without writing through them.
// Hard links preserve existing downloads, even large ones, without copying
// their bytes. If any cannot be kept, the old tree stays in place.
func keepLanguageExtras(root, staged string, staticDirs map[string]string, clean bool) error {
	if _, err := os.Lstat(root); errors.Is(err, fs.ErrNotExist) {
		return nil
	} else if err != nil {
		return err
	}
	var keep func(string, string, []languageSiteOwner) error
	keep = func(dir, dst string, sites []languageSiteOwner) error {
		site := previousSite(dir)
		if site {
			sites = append(sites, languageSiteOwner{dir: dir, static: staticDirs[dir], copies: output.SiteCopies(dir)})
		}
		entries, err := os.ReadDir(dir)
		if err != nil {
			return err
		}
		for _, entry := range entries {
			name := entry.Name()
			file, next := filepath.Join(dir, name), filepath.Join(dst, name)
			if site && (name == "assets" || name == "sitemap.xml" || name == "robots.txt" || name == ".nojekyll" ||
				name == "search-index.json" || name == "search-index.js" || name == output.SiteInfoFile || name == "reader-contents.json") {
				continue
			}
			existing, err := os.Lstat(next)
			if err != nil && !errors.Is(err, fs.ErrNotExist) {
				return err
			}
			if existing != nil && existing.IsDir() != entry.IsDir() {
				return fmt.Errorf("site would overwrite %s; choose a separate --output directory", file)
			}
			if entry.IsDir() {
				if err := keep(file, next, sites); err != nil {
					return err
				}
				continue
			}
			if existing != nil {
				continue
			}
			if len(sites) > 0 && entry.Type().IsRegular() {
				if strings.EqualFold(filepath.Ext(name), ".html") && strings.Contains(sitePagePrefix(file, 64<<10), siteGenerator) {
					continue
				}
				if copy, err := previousLanguageCopy(file, sites); err != nil {
					return err
				} else if copy {
					continue
				}
			}
			if clean && attachment.StaticDownload(name) {
				return fmt.Errorf("%s: %s", file, sharedSiteWarning)
			}
			if err := utils.EnsureDir(dst); err != nil {
				return err
			}
			if err := os.Link(file, next); err != nil {
				return err
			}
		}
		return nil
	}
	return keep(root, staged, nil)
}

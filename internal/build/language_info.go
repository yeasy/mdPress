package build

import (
	"encoding/json"
	"errors"
	"html"
	"io/fs"
	"os"
	"path/filepath"

	"github.com/yeasy/mdpress/internal/i18n"
	"github.com/yeasy/mdpress/internal/output"
	"github.com/yeasy/mdpress/pkg/utils"
)

// describeLanguages lists the languages in each one's site.json, and in one
// at the output root when no language's site is there: whoever hosts the
// project finds every language from /site.json.
func describeLanguages(outputRoot string, summaries []languageBuildSummary, variants []languageBuild) error {
	var sites []languageBuildSummary
	for _, summary := range summaries {
		if summary.Outputs["site"] != "" {
			sites = append(sites, summary)
		}
	}
	if len(sites) == 0 {
		return nil
	}
	languages := func(from string) ([]output.SiteInfoLanguage, error) {
		list := make([]output.SiteInfoLanguage, 0, len(sites))
		for _, site := range sites {
			rel, err := filepath.Rel(from, filepath.Dir(site.Outputs["site"]))
			if err != nil {
				return nil, err
			}
			list = append(list, output.SiteInfoLanguage{
				Name: site.Name, Language: site.Language, Path: filepath.ToSlash(rel) + "/", URL: siteBaseURL(site),
			})
		}
		return list, nil
	}
	for _, variant := range variants {
		index := variant.summary.Outputs["site"]
		if index == "" || utils.FileExists(variant.config.ResolvePath(filepath.Join("static", output.SiteInfoFile))) {
			continue // The book ships its own description.
		}
		file := filepath.Join(filepath.Dir(index), output.SiteInfoFile)
		data, err := os.ReadFile(file)
		if errors.Is(err, fs.ErrNotExist) {
			continue
		}
		if err != nil {
			return err
		}
		var info output.SiteInfo
		if err := json.Unmarshal(data, &info); err != nil {
			return err
		}
		if info.Languages, err = languages(filepath.Dir(index)); err != nil {
			return err
		}
		if err := writeSiteInfo(file, info); err != nil {
			return err
		}
	}
	if summaries[0].Path == i18n.RootDir {
		return nil
	}
	list, err := languages(outputRoot)
	if err != nil {
		return err
	}
	return writeSiteInfo(filepath.Join(outputRoot, output.SiteInfoFile), output.SiteInfo{
		Title: landingTitle(sites), URL: html.UnescapeString(multilingualRootURL(summaries)), Languages: list,
	})
}

func writeSiteInfo(file string, info output.SiteInfo) error {
	data, err := info.Encode()
	if err != nil {
		return err
	}
	return os.WriteFile(file, data, 0o644)
}

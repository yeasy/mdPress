package cmd

import (
	"context"
	"fmt"
	"log/slog"
	"os"
	"path/filepath"
	"strings"

	"github.com/yeasy/mdpress/internal/build"
	"github.com/yeasy/mdpress/internal/config"
	"github.com/yeasy/mdpress/internal/server"
)

// reviewHTMLDownload uses the same delivery check as a strict HTML build.
// A POST repeats the check, so an older dialog cannot approve new attachments.
func reviewHTMLDownload(ctx context.Context, cfg *config.BookConfig, configPath string, req build.ProjectRequest, logger *slog.Logger) (server.PublishReview, error) {
	manifest, err := collectDeliveryManifest(ctx, cfg, configPath, []string{"html"})
	if err != nil {
		return server.PublishReview{}, err
	}
	review := server.PublishReview{Issues: manifest.Issues}
	for _, issue := range review.Issues {
		if issue.Severity == "error" {
			return review, nil
		}
	}
	output, err := build.ResolveBaseOutput(cfg, "")
	if err != nil {
		return review, err
	}
	output = build.PredictedOutputPaths(output, "", []string{"html"})["html"]
	html := &server.HTMLDownload{Name: filepath.Base(output), Title: manifest.Title, Author: manifest.Author}
	for _, chapter := range manifest.Chapters {
		html.Chapters = append(html.Chapters, chapter.File)
	}
	for _, item := range manifest.Attachments {
		if item.Included {
			html.Attachments = append(html.Attachments, item.File)
		} else {
			html.Sources = append(html.Sources, item.File)
		}
	}
	// A multilingual build checks every language together. This preview
	// covers only one, so its digest cannot approve the whole project.
	digest := manifest.Digest
	if cfg.LangsFile != "" {
		html.Multilingual = true
		digest = ""
		output = filepath.Join(cfg.BaseDir(), "_book")
	} else if (req.Trust.NoPlugins || len(cfg.Plugins) == 0) && cfg.PlantUML.Jar == "" && cfg.PlantUML.Server == "" {
		html.Revision = manifest.Digest
		html.Render = func() ([]byte, error) {
			return build.RenderPreviewHTML(ctx, cfg, logger)
		}
	}
	html.Command, html.Output = previewBuildCommand(req, output, digest)
	review.HTML = html
	return review, nil
}

// The copied command runs in the directory where serve was started. Preserve
// the author's source and overrides, never the live site's --output folder.
func previewBuildCommand(req build.ProjectRequest, output, digest string) (string, string) {
	action := "build --format html --strict"
	if req.Trust.NoPlugins {
		action += " --no-plugins"
	}
	if digest != "" {
		action += " --expect-digest=" + digest
	}
	if req.Config.Explicit {
		action += " --config " + shellQuote(req.Config.Path)
	}
	if req.Summary != "" {
		action += " --summary " + shellQuote(req.Summary)
	}
	if req.SubDir != "" {
		action += " --subdir " + shellQuote(req.SubDir)
	}
	// Keep earlier exports intact. Browser downloads use the browser's save
	// dialog independently of this suggested terminal destination.
	candidate := output
	ext := filepath.Ext(output)
	for i := 2; ; i++ {
		if _, err := os.Lstat(candidate); err != nil {
			break
		}
		candidate = fmt.Sprintf("%s-%d%s", strings.TrimSuffix(output, ext), i, ext)
	}
	if candidate != output {
		action += " --output " + shellQuote(candidate)
	}
	source := req.Source
	if source == "" {
		source = "."
	}
	return bookCommand(action, source), candidate
}

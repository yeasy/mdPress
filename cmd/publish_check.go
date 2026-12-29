package cmd

import (
	"context"

	"github.com/yeasy/mdpress/internal/config"
	"github.com/yeasy/mdpress/internal/server"
)

// collectPublishIssues checks the preview's resolved book without the validate
// command's terminal output or report files.
func collectPublishIssues(ctx context.Context, cfg *config.BookConfig, configPath string) ([]server.PublishIssue, error) {
	return collectPublishIssuesFor(ctx, cfg, configPath, &validationRun{showAllOrphans: true})
}

func collectPublishIssuesFor(ctx context.Context, cfg *config.BookConfig, configPath string, run *validationRun) ([]server.PublishIssue, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	if cfg.IsSingleFileExport() {
		chapters := config.FlattenChapters(cfg.Chapters)
		run.checkChapterFiles(cfg, chapters)
		run.checkImageReferences(cfg, chapters)
	} else {
		run.checkUnknownConfigKeys(configPath)
		run.checkConfiguredFiles(cfg)
	}
	if err := run.checkConfiguredContent(ctx, cfg); err != nil {
		return nil, err
	}

	// Fixes are planned only for the preview; a project that cannot be
	// opened is still checked.
	fixer, fixErr := newPublishFixer(cfg, configPath)
	if fixErr == nil {
		defer fixer.Close()
	}
	var issues []server.PublishIssue
	for _, result := range run.results {
		if result.OK && !result.Warning {
			continue
		}
		severity := "error"
		if result.Warning {
			severity = "warning"
		}
		issue := server.PublishIssue{
			Kind:     result.kind,
			Severity: severity,
			Message:  result.Message,
			File:     result.file,
			Line:     result.line,
			Target:   result.target,
		}
		if result.kind == "unlisted-chapter" && cfg.OutlineFile != "" {
			issue.OutlineSource = cfg.OutlineSourceName()
		}
		if fixErr == nil {
			issue.Fixes = fixer.propose(result)
		}
		issues = append(issues, issue)
	}
	return issues, nil
}

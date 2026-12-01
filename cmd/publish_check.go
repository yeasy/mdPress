package cmd

import (
	"context"

	"github.com/yeasy/mdpress/internal/config"
	"github.com/yeasy/mdpress/internal/server"
)

// collectPublishIssues checks the preview's resolved book without the validate
// command's terminal output or report files.
func collectPublishIssues(ctx context.Context, cfg *config.BookConfig, configPath string) ([]server.PublishIssue, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	run := &validationRun{}
	run.checkUnknownConfigKeys(configPath)
	run.checkConfiguredFiles(cfg)
	if err := run.checkConfiguredContent(ctx, cfg); err != nil {
		return nil, err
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
		issues = append(issues, server.PublishIssue{
			Severity: severity,
			Message:  result.Message,
			File:     result.file,
			Line:     result.line,
		})
	}
	return issues, nil
}

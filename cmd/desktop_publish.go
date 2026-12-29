package cmd

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"io"
	"log/slog"
	"path/filepath"

	"github.com/spf13/cobra"
	"github.com/yeasy/mdpress/internal/build"
	"github.com/yeasy/mdpress/internal/config"
	"github.com/yeasy/mdpress/internal/pdf"
	"github.com/yeasy/mdpress/internal/server"
)

var desktopPublishCmd = &cobra.Command{
	Use:    "desktop-publish <folder> <check|preflight|references|preview-attachments|apply-attachments|preview-add|apply-add|preview-sync|apply-sync|preview-move|apply-move|undo-move|rename-chapter>",
	Hidden: true,
	Args:   cobra.ExactArgs(2),
	RunE: func(cmd *cobra.Command, args []string) error {
		return runDesktopPublish(cmd.Context(), args[0], args[1], cmd.InOrStdin(), cmd.OutOrStdout())
	},
}

type desktopPublishReport struct {
	Issues        []server.PublishIssue   `json:"issues"`
	Outline       *config.EditableOutline `json:"outline,omitempty"`
	OutlineError  string                  `json:"outlineError,omitempty"`
	ContentFolder string                  `json:"contentFolder,omitempty"`
}

type desktopExportRequest struct {
	File string `json:"file,omitempty"`
	PDF  bool   `json:"pdf"`
}

type desktopExportReport struct {
	Issues          []server.PublishIssue `json:"issues"`
	PDFNeedsBrowser bool                  `json:"pdfNeedsBrowser"`
}

func runDesktopPublish(ctx context.Context, directory, operation string, input io.Reader, output io.Writer) error {
	// The outline tools exist to repair SUMMARY.md, so a stale entry must
	// not keep them from opening the book.
	ctx = config.WithMissingChapters(ctx)
	request := build.ProjectRequest{Source: directory, LocalOnly: true, Config: commandConfigFile(), Trust: commandTrustFlags()}
	proj, err := build.OpenProject(request, slog.Default())
	if err != nil {
		return err
	}
	defer proj.Close(slog.Default())
	proj.Dir, err = filepath.EvalSymlinks(proj.Dir)
	if err != nil {
		return err
	}
	if operation == "undo-move" {
		return undoManuscriptMove(ctx, proj.Dir, input)
	}
	var export desktopExportRequest
	if operation == "preflight" {
		if err := decodeDesktopPublishRequest(input, &export); err != nil {
			return err
		}
		if export.File != "" {
			cfg, err := config.ExportFile(proj.Dir, export.File)
			if err != nil {
				return err
			}
			return encodeDesktopExportPreflight(ctx, proj.Dir, "", cfg, export, output)
		}
	}
	configPath, _ := proj.ConfigLocation()
	if projectRelativePath(proj.Dir, proj.Dir, configPath) == "" {
		return errors.New("use the configuration inside this project")
	}
	cfg, err := proj.LoadConfig(ctx, request, slog.Default())
	if err != nil {
		return err
	}
	if build.NeedsLanguageFolder(cfg) {
		return errors.New("open one of the book’s language folders before running a publish check")
	}
	if contentFolder := cfg.BaseDir(); filepath.Clean(contentFolder) != proj.Dir &&
		projectRelativePath(proj.Dir, proj.Dir, contentFolder) == "" {
		return errors.New("the book’s content directory is outside the project")
	}
	outlinePath := projectRelativePath(proj.Dir, proj.Dir, cfg.OutlineFile)
	encoder := json.NewEncoder(output)
	switch operation {
	case "references":
		return writeDesktopReferences(ctx, proj.Dir, cfg, input, output)
	case "preflight":
		return encodeDesktopExportPreflight(ctx, proj.Dir, configPath, cfg, export, output)
	case "check":
		report, err := readDesktopPublishReport(ctx, proj.Dir, configPath, outlinePath, cfg)
		if err != nil {
			return err
		}
		return encoder.Encode(report)
	case "preview-attachments", "apply-attachments":
		return desktopPublishAttachments(ctx, proj.Dir, configPath, cfg, operation, input, output)
	case "preview-add", "apply-add":
		if outlinePath == "" {
			return config.ErrOutlineUnsupported
		}
		var addition config.AddOutlineChapterRequest
		if err := decodeDesktopPublishRequest(input, &addition); err != nil {
			return err
		}
		if err := ctx.Err(); err != nil {
			return err
		}
		if operation == "preview-add" {
			preview, err := config.PreviewOutlineAddition(cfg, cfg.OutlineFile, addition)
			if err != nil {
				return err
			}
			return encoder.Encode(preview)
		}
		if addition.PreviewDigest == "" {
			return errors.New("review the outline change before applying it")
		}
		return config.AddOutlineChapter(cfg, cfg.OutlineFile, addition)
	case "preview-sync", "apply-sync":
		var sync config.OutlineSyncRequest
		if err := decodeDesktopPublishRequest(input, &sync); err != nil {
			return err
		}
		if outlinePath == "" {
			// A book without an outline file has nothing to keep in step.
			return encoder.Encode(config.OutlineSyncPlan{Additions: []config.OutlineSyncAddition{}, Changes: []config.OutlineSyncChange{}})
		}
		if err := ctx.Err(); err != nil {
			return err
		}
		var plan *config.OutlineSyncPlan
		if operation == "preview-sync" {
			plan, err = config.PlanOutlineSync(cfg, cfg.OutlineFile, sync)
		} else {
			plan, err = config.SyncOutline(cfg, cfg.OutlineFile, sync)
		}
		if err != nil {
			return err
		}
		return encoder.Encode(plan)
	case "preview-move", "apply-move":
		var move manuscriptMoveRequest
		if err := decodeDesktopPublishRequest(input, &move); err != nil {
			return err
		}
		preview, err := previewManuscriptMove(ctx, proj.Dir, cfg, outlinePath, move)
		if err != nil {
			return err
		}
		if operation == "preview-move" {
			return encoder.Encode(preview)
		}
		if move.Digest == "" || move.Digest != preview.Digest {
			return errors.New("the move has changed; preview it again before applying")
		}
		undo, err := applyManuscriptMove(ctx, proj.Dir, preview)
		if err != nil {
			return err
		}
		return encoder.Encode(undo)
	case "rename-chapter":
		var rename chapterRenameRequest
		if err := decodeDesktopPublishRequest(input, &rename); err != nil {
			return err
		}
		result, err := renameChapter(ctx, proj.Dir, cfg, outlinePath, rename)
		if err != nil {
			return err
		}
		return encoder.Encode(result)
	default:
		return errors.New("choose a desktop publishing operation")
	}
}

func encodeDesktopExportPreflight(ctx context.Context, root, configPath string, cfg *config.BookConfig, request desktopExportRequest, out io.Writer) error {
	issues, err := readDesktopPublishIssues(ctx, root, configPath, "", cfg)
	if err != nil {
		return err
	}
	return json.NewEncoder(out).Encode(desktopExportReport{
		Issues: issues, PDFNeedsBrowser: request.PDF && pdf.CheckPDFEngineAvailable() != nil,
	})
}

func decodeDesktopPublishRequest(input io.Reader, request any) error {
	return decodeDesktopPublishRequestSize(input, request, 64<<10)
}

func decodeDesktopPublishRequestSize(input io.Reader, request any, limit int64) error {
	data, err := io.ReadAll(io.LimitReader(input, limit+1))
	if err != nil {
		return err
	}
	if int64(len(data)) > limit {
		return errors.New("desktop publishing request is too large")
	}
	decoder := json.NewDecoder(bytes.NewReader(data))
	decoder.DisallowUnknownFields()
	var extra json.RawMessage
	if decoder.Decode(request) != nil || decoder.Decode(&extra) != io.EOF {
		return errors.New("expected one desktop publishing request")
	}
	return nil
}

func readDesktopPublishReport(ctx context.Context, root, configPath, outlinePath string, cfg *config.BookConfig) (*desktopPublishReport, error) {
	issues, err := readDesktopPublishIssues(ctx, root, configPath, outlinePath, cfg)
	if err != nil {
		return nil, err
	}
	report := &desktopPublishReport{Issues: issues, ContentFolder: projectRelativePath(root, root, cfg.BaseDir())}
	if outlinePath != "" {
		outline, err := config.ReadEditableOutline(cfg, cfg.OutlineFile)
		if err != nil {
			report.OutlineError = err.Error()
		} else {
			outline.Source = outlinePath
			report.Outline = outline
		}
	}
	return report, ctx.Err()
}

func readDesktopPublishIssues(ctx context.Context, root, configPath, outlinePath string, cfg *config.BookConfig) ([]server.PublishIssue, error) {
	issues, err := collectPublishIssues(ctx, cfg, configPath)
	if err != nil {
		return nil, err
	}
	if issues == nil {
		issues = []server.PublishIssue{}
	}
	for i := range issues {
		issue := &issues[i]
		if issue.Kind == "unknown-config-key" {
			issue.File = projectRelativePath(root, root, configPath)
		} else {
			issue.File = projectRelativePath(root, cfg.BaseDir(), issue.File)
		}
		issue.Target = projectRelativePath(root, cfg.BaseDir(), issue.Target)
		if issue.OutlineSource != "" {
			issue.OutlineSource = outlinePath
		}
	}
	return issues, ctx.Err()
}

func projectRelativePath(root, base, file string) string {
	if file == "" {
		return ""
	}
	if !filepath.IsAbs(file) {
		file = filepath.Join(base, file)
	}
	rel, err := filepath.Rel(root, file)
	if err != nil || rel == "." || !filepath.IsLocal(rel) {
		return ""
	}
	return filepath.ToSlash(rel)
}

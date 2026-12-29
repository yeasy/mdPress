package cmd

import (
	"errors"
	"path/filepath"
	"strings"

	"github.com/spf13/cobra"
	"github.com/yeasy/mdpress/internal/exportrecord"
)

// Desktop exports are first built in a staging area. Record their final
// destinations only after the app has successfully installed the files.
var desktopRecordExportCmd = &cobra.Command{
	Use:    "desktop-record-export",
	Hidden: true,
	Args:   cobra.NoArgs,
	RunE: func(cmd *cobra.Command, args []string) error {
		var request struct {
			Root   string `json:"root"`
			Output string `json:"output"`
			Format string `json:"format"`
		}
		if err := decodeDesktopPublishRequest(cmd.InOrStdin(), &request); err != nil {
			return err
		}
		if !filepath.IsAbs(request.Root) || !filepath.IsAbs(request.Output) {
			return errors.New("expected absolute project and export paths")
		}
		switch request.Format {
		case "site":
			request.Output = filepath.Join(request.Output, "index.html")
		case "html", "pdf", "epub":
			if !strings.EqualFold(filepath.Ext(request.Output), "."+request.Format) {
				return errors.New("export extension does not match the format")
			}
		default:
			return errors.New("unknown export format")
		}
		exportrecord.Remember(request.Root, map[string]string{request.Format: request.Output})
		return nil
	},
}

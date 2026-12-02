package cmd

import (
	"errors"
	"fmt"
	"io"

	"github.com/spf13/cobra"
	"github.com/yeasy/mdpress/internal/markdown"
)

var desktopHeadingCmd = &cobra.Command{
	Use:    "desktop-heading-line <anchor>",
	Hidden: true,
	Args:   cobra.ExactArgs(1),
	RunE: func(cmd *cobra.Command, args []string) error {
		const limit = 8 << 20
		source, err := io.ReadAll(io.LimitReader(cmd.InOrStdin(), limit+1))
		if err != nil {
			return err
		}
		if len(source) > limit {
			return errors.New("draft exceeds the Markdown editor limit")
		}
		for _, heading := range markdown.NewParser().SourceHeadings(source) {
			if heading.ID == args[0] {
				_, err := fmt.Fprintln(cmd.OutOrStdout(), heading.Line)
				return err
			}
		}
		return nil
	},
}

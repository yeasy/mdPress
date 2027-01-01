package cmd

import (
	"encoding/json"

	"github.com/spf13/cobra"
	"github.com/yeasy/mdpress/internal/library"
)

var desktopLibraryNamesOnly bool

// desktopLibraryCmd tells the desktop app what a folder holds, so that the app
// and the web shelf agree on it.
var desktopLibraryCmd = &cobra.Command{
	Use:    "desktop-library <folder>",
	Hidden: true,
	Args:   cobra.ExactArgs(1),
	RunE: func(cmd *cobra.Command, args []string) error {
		found := library.Detect(args[0])
		answer := struct {
			Kind  library.Kind     `json:"kind"`
			Books []library.Volume `json:"books"`
		}{Kind: found.Kind}
		if desktopLibraryNamesOnly {
			for _, book := range found.Books {
				answer.Books = append(answer.Books, library.Volume{Entry: book})
			}
		} else if found.Kind == library.Book {
			// The welcome page shows the cover of a book opened by itself.
			answer.Books = library.Read(cmd.Context(), args[0], []library.Entry{{ID: "."}})
		} else {
			answer.Books = library.Read(cmd.Context(), args[0], found.Books)
		}
		return json.NewEncoder(cmd.OutOrStdout()).Encode(answer)
	},
}

func init() {
	desktopLibraryCmd.Flags().BoolVar(&desktopLibraryNamesOnly, "names-only", false, "Find the books without reading them")
}

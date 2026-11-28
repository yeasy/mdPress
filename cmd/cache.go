// cache.go implements `mdpress cache`, the CLI entry point for inspecting and
// clearing the runtime cache directory. Until it existed the parsed-chapter
// cache was write-only from the user's point of view: it grew with every edit
// of every chapter and the only way to reclaim the space was to know the
// directory layout and delete it by hand.
package cmd

import (
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"sort"
	"strings"

	"github.com/spf13/cobra"

	"github.com/yeasy/mdpress/pkg/utils"
)

var cacheCmd = &cobra.Command{
	Use:   "cache",
	Short: "Inspect or clear the mdpress runtime cache",
	Long: `Inspect or clear the caches mdpress keeps between builds.

Subcommands:
  cache info   Show the cache location, entry count, and size
  cache clear  Delete mdpress's cached entries

mdpress caches parsed chapters (and other build intermediates) under a runtime
cache directory so unchanged chapters are not re-rendered. Entries unused for
two weeks are pruned automatically; this command is for reclaiming the space
now, or for forcing a fully cold rebuild.

The location can be overridden with --cache-dir or MDPRESS_CACHE_DIR, and
caching can be turned off for a single command with --no-cache.

Examples:
  mdpress cache info
  mdpress cache clear`,

	RunE: func(cmd *cobra.Command, args []string) error {
		if len(args) == 0 {
			return cmd.Help()
		}
		hint := ""
		if suggestions := cmd.SuggestionsFor(args[0]); len(suggestions) > 0 {
			hint = fmt.Sprintf("\n\nDid you mean this?\n\t%s", strings.Join(suggestions, "\n\t"))
		}
		return fmt.Errorf("unknown cache sub-command %q%s\n\nRun 'mdpress cache --help' to see the available sub-commands", args[0], hint)
	},
}

var cacheInfoCmd = &cobra.Command{
	Use:   "info",
	Short: "Show the cache location, entry count, and size",
	Args:  cobra.NoArgs,
	RunE: func(cmd *cobra.Command, args []string) error {
		return executeCacheInfo(utils.CacheRootDir())
	},
}

var cacheClearCmd = &cobra.Command{
	Use:   "clear",
	Short: "Delete mdpress's cached entries",
	Long: `Delete the entries mdpress keeps in its cache directory.

Only mdpress's own subdirectories (parsed-chapters, images, chrome-runtime) are
deleted, and the cache directory itself is removed once it is empty. If the
directory is not tagged as an mdpress cache (CACHEDIR.TAG) and holds anything
mdpress did not create (say --cache-dir points at a book project, or at a shared
directory such as ~/.cache), nothing is deleted and the command fails.`,
	Args: cobra.NoArgs,
	RunE: func(cmd *cobra.Command, args []string) error {
		return executeCacheClear(utils.CacheRootDir())
	},
}

func init() {
	cacheCmd.SuggestionsMinimumDistance = 2
	cacheCmd.AddCommand(cacheInfoCmd)
	cacheCmd.AddCommand(cacheClearCmd)
}

// formatCacheSize renders a byte count in the largest unit that keeps it
// readable, so a 133 MB cache does not report itself as 139460608.
func formatCacheSize(n int64) string {
	const unit = 1024
	if n < unit {
		return fmt.Sprintf("%d B", n)
	}
	value := float64(n)
	units := []string{"KB", "MB", "GB", "TB"}
	var suffix string
	for _, u := range units {
		value /= unit
		suffix = u
		if value < unit {
			break
		}
	}
	return fmt.Sprintf("%.1f %s", value, suffix)
}

// cacheUsage is the measured size of one cache directory.
type cacheUsage struct {
	// Files counts regular files, i.e. cache entries.
	Files int
	// Bytes is their total size on disk.
	Bytes int64
}

// measureCacheDir walks root and totals the entries it holds. A missing
// directory is not an error: never having built anything is a valid state.
func measureCacheDir(root string) (cacheUsage, error) {
	var usage cacheUsage
	err := filepath.WalkDir(root, func(path string, d fs.DirEntry, err error) error {
		if err != nil {
			// An unreadable subtree should not abort the whole report.
			if os.IsNotExist(err) {
				return nil
			}
			return err
		}
		if d.IsDir() {
			return nil
		}
		info, infoErr := d.Info()
		if infoErr != nil {
			return nil //nolint:nilerr // a file that vanished mid-walk is not a failure
		}
		usage.Files++
		usage.Bytes += info.Size()
		return nil
	})
	if err != nil && !os.IsNotExist(err) {
		return usage, err
	}
	return usage, nil
}

// cacheSubdirUsage measures each immediate subdirectory of root, so `cache
// info` can attribute the space to the cache that is actually using it.
func cacheSubdirUsage(root string) (map[string]cacheUsage, error) {
	entries, err := os.ReadDir(root)
	if err != nil {
		if os.IsNotExist(err) {
			return nil, nil
		}
		return nil, err
	}
	usage := make(map[string]cacheUsage)
	for _, entry := range entries {
		if !entry.IsDir() {
			continue
		}
		sub, err := measureCacheDir(filepath.Join(root, entry.Name()))
		if err != nil {
			return nil, err
		}
		usage[entry.Name()] = sub
	}
	return usage, nil
}

// cacheOptedOut reports the explicit MDPRESS_DISABLE_CACHE opt-out (which
// --no-cache sets), using the same truthy values as utils.CacheDisabled.
func cacheOptedOut() bool {
	switch strings.ToLower(strings.TrimSpace(os.Getenv("MDPRESS_DISABLE_CACHE"))) {
	case "1", "true", "yes", "on":
		return true
	}
	return false
}

func executeCacheInfo(root string) error {
	utils.Header("mdpress Cache")
	fmt.Println()
	fmt.Printf("  Location: %s\n", root)

	// Inspecting the cache must not change it. utils.CacheDisabled() creates a
	// missing cache root (it vets the directory by making it), so consult it
	// only once the root is known to exist; before that, the explicit opt-out
	// is the only reason caching could be off.
	_, statErr := os.Stat(root)
	exists := statErr == nil
	switch {
	case cacheOptedOut():
		utils.Warning("Caching is disabled for this command (--no-cache / MDPRESS_DISABLE_CACHE)")
	case exists && utils.CacheDisabled():
		utils.Warning("Caching is disabled: the cache directory is not private to this user")
	}

	if os.IsNotExist(statErr) {
		fmt.Println("  Entries:  0 (cache directory does not exist yet)")
		return nil
	}

	total, err := measureCacheDir(root)
	if err != nil {
		return fmt.Errorf("failed to measure cache directory: %w", err)
	}
	fmt.Printf("  Entries:  %d\n", total.Files)
	fmt.Printf("  Size:     %s\n", formatCacheSize(total.Bytes))

	subUsage, err := cacheSubdirUsage(root)
	if err != nil {
		return fmt.Errorf("failed to measure cache directory: %w", err)
	}
	names := make([]string, 0, len(subUsage))
	for name := range subUsage {
		names = append(names, name)
	}
	sort.Strings(names)
	if len(names) > 0 {
		fmt.Println()
		for _, name := range names {
			u := subUsage[name]
			fmt.Printf("    %-20s %6d entries  %10s\n", name, u.Files, formatCacheSize(u.Bytes))
		}
	}

	fmt.Println()
	fmt.Println("  Run 'mdpress cache clear' to reclaim this space.")
	return nil
}

// mdpressCacheSubdirs is every directory mdpress creates directly under the
// cache root, current and legacy. `cache clear` deletes these and nothing else:
//   - parsed-chapters: cmd/chapter_cache.go
//   - images:          remote images downloaded for a build (pkg/utils/image.go,
//     cmd/chapter_pipeline.go)
//   - chrome-runtime:  per-run Chrome profiles for PDF output (internal/pdf)
//   - build:           written by releases before v0.6.7; no longer created
var mdpressCacheSubdirs = []string{"parsed-chapters", "images", "chrome-runtime", "build"}

// cacheDirTagName and cacheDirTagSignature come from the Cache Directory
// Tagging Specification (https://bford.info/cachedir/). A tagged directory is
// skipped by backup tools (restic, borg, tar --exclude-caches), and mdpress
// treats a tag that names mdpress as proof that it created the directory.
const (
	cacheDirTagName      = "CACHEDIR.TAG"
	cacheDirTagSignature = "Signature: 8a477f597d28d172789f06886806bc55"
	// cacheDirTagContent is what mdpress writes when it creates a cache root.
	cacheDirTagContent = cacheDirTagSignature + "\n" +
		"# This file is a cache directory tag created by mdpress.\n" +
		"# For information about cache directory tags, see https://bford.info/cachedir/\n"
)

// cacheNeutralEntries are files the operating system drops into any directory
// a file manager has opened. They are not evidence that someone else uses the
// directory, and they do not keep an otherwise empty cache root alive.
var cacheNeutralEntries = map[string]bool{
	".DS_Store":   true,
	"Thumbs.db":   true,
	"desktop.ini": true,
}

func isMdpressCacheSubdir(name string) bool {
	for _, sub := range mdpressCacheSubdirs {
		if name == sub {
			return true
		}
	}
	return false
}

// hasMdpressCacheTag reports whether root carries a CACHEDIR.TAG written by
// mdpress: the spec's signature followed by a comment naming mdpress. A tag
// from another tool marks someone else's cache, not ours.
func hasMdpressCacheTag(root string) bool {
	data, err := os.ReadFile(filepath.Join(root, cacheDirTagName))
	if err != nil {
		return false
	}
	content := string(data)
	return strings.HasPrefix(content, cacheDirTagSignature) && strings.Contains(content, "mdpress")
}

// cacheRootContents splits a cache root's entries into what mdpress owns and
// what it does not. An entry with a known subdirectory name only counts as
// mdpress's when it is a real directory: a symlink or a file of that name was
// put there by someone else.
type cacheRootContents struct {
	tagged  bool
	owned   []string // mdpress subdirectories present under root
	foreign []string // everything mdpress did not create
}

func inspectCacheRoot(root string) (cacheRootContents, error) {
	var contents cacheRootContents
	entries, err := os.ReadDir(root)
	if err != nil {
		return contents, err
	}
	contents.tagged = hasMdpressCacheTag(root)
	for _, entry := range entries {
		name := entry.Name()
		switch {
		case isMdpressCacheSubdir(name) && entry.IsDir():
			contents.owned = append(contents.owned, name)
		case name == cacheDirTagName && contents.tagged, cacheNeutralEntries[name]:
			// Neither ours to report nor someone else's.
		default:
			contents.foreign = append(contents.foreign, name)
		}
	}
	return contents, nil
}

// executeCacheClear deletes mdpress's cache entries under root.
//
// root comes from --cache-dir or MDPRESS_CACHE_DIR and can be anything — the
// book project (`--cache-dir .`), a shared directory such as ~/.cache, or the
// home directory. This used to os.RemoveAll it. Now mdpress only deletes what
// it can prove it created:
//
//   - only its own subdirectories (mdpressCacheSubdirs), never other entries;
//   - only when the root is tagged as an mdpress cache or holds nothing but
//     mdpress entries. An untagged root with anything else in it is refused
//     outright, because a known name is not proof of ownership there: a book
//     project has its own images/ directory;
//   - the root itself only once it is empty apart from the tag and OS metadata.
func executeCacheClear(root string) error {
	contents, err := inspectCacheRoot(root)
	if err != nil {
		if os.IsNotExist(err) {
			utils.Success("Cache is already empty: %s", root)
			return nil
		}
		return fmt.Errorf("failed to read cache directory %s: %w", root, err)
	}

	if !contents.tagged && len(contents.foreign) > 0 {
		return refuseForeignCacheRoot(root, contents.foreign)
	}

	var usage cacheUsage
	for _, name := range contents.owned {
		sub, err := measureCacheDir(filepath.Join(root, name))
		if err != nil {
			return fmt.Errorf("failed to measure cache directory: %w", err)
		}
		usage.Files += sub.Files
		usage.Bytes += sub.Bytes
	}
	for _, name := range contents.owned {
		dir := filepath.Join(root, name)
		if err := os.RemoveAll(dir); err != nil {
			return fmt.Errorf("failed to remove cache directory %s: %w", dir, err)
		}
	}
	if len(contents.foreign) == 0 {
		removeEmptiedCacheRoot(root)
	}

	if usage.Files == 0 {
		utils.Success("Cache is already empty: %s", root)
		return nil
	}
	utils.Success("Cleared %d cache entries (%s) from %s", usage.Files, formatCacheSize(usage.Bytes), root)
	return nil
}

// refuseForeignCacheRoot explains why an untagged cache root was left alone.
func refuseForeignCacheRoot(root string, foreign []string) error {
	sort.Strings(foreign)
	shown := foreign
	const maxShown = 5
	more := ""
	if len(shown) > maxShown {
		more = fmt.Sprintf(", and %d more", len(shown)-maxShown)
		shown = shown[:maxShown]
	}
	return fmt.Errorf("refusing to clear %s: it holds files mdpress did not create (%s%s)\n\n"+
		"mdpress only clears a directory it can identify as its own cache. Point --cache-dir or\n"+
		"MDPRESS_CACHE_DIR at a dedicated directory, or delete mdpress's subdirectories there\n"+
		"yourself: %s",
		root, strings.Join(shown, ", "), more, strings.Join(mdpressCacheSubdirs, ", "))
}

// removeEmptiedCacheRoot deletes root once nothing but the cache tag and OS
// metadata remains. Best-effort: a root that cannot be removed is still a
// cleared cache.
func removeEmptiedCacheRoot(root string) {
	entries, err := os.ReadDir(root)
	if err != nil {
		return
	}
	for _, entry := range entries {
		name := entry.Name()
		if name != cacheDirTagName && !cacheNeutralEntries[name] {
			return
		}
	}
	for _, entry := range entries {
		_ = os.Remove(filepath.Join(root, entry.Name()))
	}
	_ = os.Remove(root)
}

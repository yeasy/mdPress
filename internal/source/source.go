// Package source resolves and prepares book content sources.
// mdpress can read from local directories and GitHub repositories through the Source interface.
package source

import (
	"errors"
	"fmt"
	"path/filepath"
	"regexp"
	"strings"
	"time"
)

// Source is the shared interface implemented by all source providers.
type Source interface {
	// Prepare returns a local readable directory for the source content.
	Prepare() (string, error)

	// Cleanup releases temporary resources such as cloned repositories.
	Cleanup() error

	// Type returns the source type identifier, for example "local" or "github".
	Type() string
}

// Options configures source resolution.
type Options struct {
	Branch       string        // Branch override for remote repository sources.
	SubDir       string        // Subdirectory to use inside the source.
	CloneTimeout time.Duration // Override the default git clone timeout; zero uses the default.
}

// githubURLPattern matches GitHub repository URLs.
var githubURLPattern = regexp.MustCompile(
	`^(?:https?://)?(?:www\.)?github\.com/([^/]+)/([^/\s?#]+)(?:\.git)?(?:/.*)?$`,
)

// Detect infers a source type from user input.
func Detect(input string, opts Options) (Source, error) {
	input = strings.TrimSpace(input)
	if input == "" {
		return nil, errors.New("input path cannot be empty")
	}

	// Handle GitHub repository URLs first.
	if isGitHubURL(input) {
		owner, repo := parseGitHubURL(input)
		if owner == "" || repo == "" {
			return nil, fmt.Errorf("failed to parse GitHub repository URL: %s", input)
		}
		return NewGitHubSource(owner, repo, opts), nil
	}

	// Reject non-GitHub remote URLs with a clear message.
	lower := strings.ToLower(input)
	if (strings.HasPrefix(lower, "http://") || strings.HasPrefix(lower, "https://")) &&
		!strings.Contains(lower, "github.com") {
		return nil, fmt.Errorf("unsupported remote URL: %s (only GitHub repository URLs are supported)", input)
	}

	// Everything else is treated as a local path.
	return NewLocalSource(input, opts), nil
}

// isGitHubURL reports whether the input looks like a GitHub repository URL.
func isGitHubURL(input string) bool {
	return githubURLPattern.MatchString(input)
}

// parseGitHubURL extracts owner and repo from a GitHub URL.
func parseGitHubURL(input string) (owner, repo string) {
	matches := githubURLPattern.FindStringSubmatch(input)
	if len(matches) < 3 {
		return "", ""
	}
	owner = matches[1]
	repo = strings.TrimSuffix(matches[2], ".git")
	return owner, repo
}

// GitHubProject identifies the book the clone reads, without the temporary
// checkout path or any URL components that Detect discards.
func GitHubProject(input string, opts Options) string {
	owner, repo := parseGitHubURL(strings.TrimSpace(input))
	if owner == "" || repo == "" {
		return ""
	}
	return strings.ToLower(owner+"/"+repo) + "\x00" + opts.Branch + "\x00" + filepath.ToSlash(filepath.Clean(opts.SubDir))
}

package cmd

import (
	"context"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"

	"github.com/yeasy/mdpress/internal/config"
)

// doctor is a diagnostic: looking at the cache must not create it.
// utils.CacheDisabled creates the cache root as a side effect, which left a
// cache directory behind on every machine doctor was run on.
func TestDoctorDoesNotCreateCacheRoot(t *testing.T) {
	defer suppressOutput(t)()
	tmpDir := t.TempDir()
	cacheRoot := filepath.Join(tmpDir, "no-such-cache")
	t.Setenv("MDPRESS_CACHE_DIR", cacheRoot)
	t.Setenv("MDPRESS_DISABLE_CACHE", "")

	if err := executeDoctor(context.Background(), tmpDir); err != nil {
		t.Fatalf("executeDoctor: %v", err)
	}
	if _, err := os.Stat(cacheRoot); !os.IsNotExist(err) {
		t.Errorf("doctor created the cache root %s (stat err = %v)", cacheRoot, err)
	}
}

func TestDoctorCacheStatus(t *testing.T) {
	tmpDir := t.TempDir()
	private := filepath.Join(tmpDir, "private")
	if err := os.Mkdir(private, 0o700); err != nil {
		t.Fatal(err)
	}
	file := filepath.Join(tmpDir, "file")
	if err := os.WriteFile(file, nil, 0o600); err != nil {
		t.Fatal(err)
	}

	tests := []struct {
		name         string
		root         string
		optOut       string
		wantDisabled bool
		wantStatus   bool
	}{
		{"usable", private, "", false, false},
		{"missing", filepath.Join(tmpDir, "missing"), "", false, true},
		{"opted out", private, "1", true, true},
		{"not a directory", file, "", true, true},
	}
	if runtime.GOOS != "windows" {
		shared := filepath.Join(tmpDir, "shared")
		if err := os.Mkdir(shared, 0o700); err != nil {
			t.Fatal(err)
		}
		if err := os.Chmod(shared, 0o777); err != nil { //nolint:gosec // G302: the test needs a world-writable directory
			t.Fatal(err)
		}
		tests = append(tests, struct {
			name         string
			root         string
			optOut       string
			wantDisabled bool
			wantStatus   bool
		}{"writable by others", shared, "", true, true})
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Setenv("MDPRESS_DISABLE_CACHE", tt.optOut)
			disabled, status := doctorCacheStatus(tt.root)
			if disabled != tt.wantDisabled || (status != "") != tt.wantStatus {
				t.Errorf("doctorCacheStatus(%s) = (%v, %q), want disabled=%v, status set=%v",
					tt.root, disabled, status, tt.wantDisabled, tt.wantStatus)
			}
		})
	}
	if _, err := os.Stat(filepath.Join(tmpDir, "missing")); !os.IsNotExist(err) {
		t.Error("doctorCacheStatus created the missing cache root")
	}
}

// doctor says whether each plugin runs in persistent mode: one process for
// the whole build rather than one per hook call is what makes a plugin cheap
// on a large book.
func TestCheckPluginsReportsPersistentMode(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("the fixture plugins are POSIX shell scripts")
	}
	defer suppressOutput(t)()

	tmpDir := t.TempDir()
	pluginDir := filepath.Join(tmpDir, "plugins")
	if err := os.MkdirAll(pluginDir, 0o755); err != nil {
		t.Fatal(err)
	}
	writePlugin := func(name, info string) {
		t.Helper()
		script := "#!/bin/sh\ncase \"$1\" in\n  --mdpress-info) echo '" + info + "' ;;\n  --mdpress-hooks) echo '[\"after_parse\"]' ;;\nesac\n"
		if err := os.WriteFile(filepath.Join(pluginDir, name), []byte(script), 0o755); err != nil { //nolint:gosec // G306: the plugin must be executable
			t.Fatal(err)
		}
	}
	writePlugin("fast", `{"version":"2.0.0","persistent":true}`)
	writePlugin("plain", `{"version":"1.0.0"}`)
	writeTestFile(t, filepath.Join(tmpDir, "ch1.md"), "# Chapter 1\n")
	writeTestFile(t, filepath.Join(tmpDir, "book.yaml"), `book:
  title: "Test"
chapters:
  - title: "Ch1"
    file: "ch1.md"
plugins:
  - name: fast
    path: ./plugins/fast
  - name: plain
    path: ./plugins/plain
`)
	cfg, err := config.Load(filepath.Join(tmpDir, "book.yaml"))
	if err != nil {
		t.Fatal(err)
	}

	report := &doctorReport{}
	checkPlugins(tmpDir, cfg, report)

	if !report.PluginsValid {
		t.Fatal("both plugins speak the protocol")
	}
	got := map[string]bool{}
	for _, p := range report.Plugins {
		got[p.Name] = p.Persistent
	}
	if len(got) != 2 || !got["fast"] || got["plain"] {
		t.Errorf("persistent mode per plugin = %v, want fast=true plain=false", got)
	}
	if md := renderDoctorMarkdown(*report); !strings.Contains(md, `- Plugin "fast": version 2.0.0, 1 hook(s), persistent mode: true`) {
		t.Errorf("Markdown report does not list the plugin's mode:\n%s", md)
	}
}

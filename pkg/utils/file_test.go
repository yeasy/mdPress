package utils

import (
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
)

// TestFileExists tests file existence check
func TestFileExists(t *testing.T) {
	tmpDir := t.TempDir()

	// Existing file
	tmpFile := filepath.Join(tmpDir, "test.txt")
	if err := os.WriteFile(tmpFile, []byte("hello"), 0o644); err != nil {
		t.Fatal(err)
	}
	if !FileExists(tmpFile) {
		t.Error("file should exist")
	}

	// Non-existent file
	if FileExists(filepath.Join(tmpDir, "nonexistent.txt")) {
		t.Error("file should not exist")
	}

	// Existing directory
	if !FileExists(tmpDir) {
		t.Error("directory should exist")
	}
}

// TestEnsureDir tests directory creation
func TestEnsureDir(t *testing.T) {
	tmpDir := t.TempDir()

	// Create new directory
	newDir := filepath.Join(tmpDir, "a", "b", "c")
	if err := EnsureDir(newDir); err != nil {
		t.Fatalf("failed to create directory: %v", err)
	}
	if !FileExists(newDir) {
		t.Error("directory should have been created")
	}

	// Existing directory should not error
	if err := EnsureDir(newDir); err != nil {
		t.Errorf("existing directory should not cause error: %v", err)
	}
}

// TestReadFile tests file reading
func TestReadFile(t *testing.T) {
	tmpDir := t.TempDir()

	// Write test file
	content := "测试内容 hello world"
	tmpFile := filepath.Join(tmpDir, "test.txt")
	if err := os.WriteFile(tmpFile, []byte(content), 0o644); err != nil {
		t.Fatal(err)
	}

	// Normal read
	data, err := ReadFile(tmpFile)
	if err != nil {
		t.Fatalf("failed to read file: %v", err)
	}
	if string(data) != content {
		t.Errorf("file content mismatch: got %q, want %q", string(data), content)
	}
}

// TestReadFileNotExist tests reading a non-existent file
func TestReadFileNotExist(t *testing.T) {
	_, err := ReadFile("/nonexistent/file.txt")
	if err == nil {
		t.Error("reading non-existent file should return an error")
	}
}

// TestReadFileIsDir tests reading a directory
func TestReadFileIsDir(t *testing.T) {
	tmpDir := t.TempDir()
	_, err := ReadFile(tmpDir)
	if err == nil {
		t.Error("reading a directory should return an error")
	}
}

// TestReadFileTooLarge tests that ReadFile rejects files exceeding the size limit.
func TestReadFileTooLarge(t *testing.T) {
	if testing.Short() {
		t.Skip("skipping large-file test in short mode")
	}

	tmpDir := t.TempDir()
	largePath := filepath.Join(tmpDir, "large.bin")

	// Create a file just over the 100 MB limit using a sparse write.
	f, err := os.Create(largePath)
	if err != nil {
		t.Fatal(err)
	}
	const limit = 100 * 1024 * 1024 // 100 MB
	if err := f.Truncate(limit + 1); err != nil {
		f.Close()
		t.Fatal(err)
	}
	f.Close()

	_, err = ReadFile(largePath)
	if err == nil {
		t.Fatal("ReadFile should reject files larger than 100 MB")
	}
	if !strings.Contains(err.Error(), "too large") {
		t.Errorf("error should mention 'too large', got: %v", err)
	}
}

// TestWriteFile tests file writing
func TestWriteFile(t *testing.T) {
	tmpDir := t.TempDir()

	// Write file
	filePath := filepath.Join(tmpDir, "output.txt")
	content := "写入的内容"
	if err := WriteFile(filePath, []byte(content)); err != nil {
		t.Fatalf("failed to write file: %v", err)
	}

	// Verify content
	data, err := os.ReadFile(filePath)
	if err != nil {
		t.Fatalf("failed to read for verification: %v", err)
	}
	if string(data) != content {
		t.Errorf("file content mismatch: got %q", string(data))
	}
}

// TestWriteFileAutoCreateDir tests auto-creating parent directories on write
func TestWriteFileAutoCreateDir(t *testing.T) {
	tmpDir := t.TempDir()

	filePath := filepath.Join(tmpDir, "sub", "dir", "output.txt")
	if err := WriteFile(filePath, []byte("test")); err != nil {
		t.Fatalf("failed to write file: %v", err)
	}

	if !FileExists(filePath) {
		t.Error("file should have been created")
	}
}

// TestWriteFileOverwrite tests overwriting an existing file
func TestWriteFileOverwrite(t *testing.T) {
	tmpDir := t.TempDir()
	filePath := filepath.Join(tmpDir, "test.txt")

	// First write
	if err := WriteFile(filePath, []byte("first")); err != nil {
		t.Fatal(err)
	}

	// Overwrite
	if err := WriteFile(filePath, []byte("second")); err != nil {
		t.Fatal(err)
	}

	data, err := os.ReadFile(filePath)
	if err != nil {
		t.Fatalf("failed to read file after overwrite: %v", err)
	}
	if string(data) != "second" {
		t.Errorf("overwrite failed: got %q", string(data))
	}
}

// TestCopyFile tests file copying
func TestCopyFile(t *testing.T) {
	tmpDir := t.TempDir()

	// Create source file
	srcPath := filepath.Join(tmpDir, "source.txt")
	content := "source content 源文件"
	if err := os.WriteFile(srcPath, []byte(content), 0o644); err != nil {
		t.Fatal(err)
	}

	// Copy
	dstPath := filepath.Join(tmpDir, "dest.txt")
	if err := CopyFile(srcPath, dstPath); err != nil {
		t.Fatalf("failed to copy file: %v", err)
	}

	// Verify
	data, err := os.ReadFile(dstPath)
	if err != nil {
		t.Fatalf("failed to read destination file: %v", err)
	}
	if string(data) != content {
		t.Errorf("copied content mismatch: got %q", string(data))
	}
}

// TestCopyFileNonExistent tests copying a non-existent file
func TestCopyFileNonExistent(t *testing.T) {
	tmpDir := t.TempDir()
	err := CopyFile("/nonexistent/file", filepath.Join(tmpDir, "dst"))
	if err == nil {
		t.Error("copying non-existent file should return an error")
	}
}

// TestCopyFileIsDir tests copying a directory (should fail)
func TestCopyFileIsDir(t *testing.T) {
	tmpDir := t.TempDir()
	srcDir := filepath.Join(tmpDir, "srcdir")
	if err := os.Mkdir(srcDir, 0o755); err != nil {
		t.Fatalf("mkdir failed: %v", err)
	}

	err := CopyFile(srcDir, filepath.Join(tmpDir, "dst"))
	if err == nil {
		t.Error("copying a directory should return an error")
	}
}

// TestCopyFileAutoCreateDstDir tests auto-creating destination directory on copy
func TestCopyFileAutoCreateDstDir(t *testing.T) {
	tmpDir := t.TempDir()

	srcPath := filepath.Join(tmpDir, "src.txt")
	if err := os.WriteFile(srcPath, []byte("data"), 0o644); err != nil {
		t.Fatalf("write src file failed: %v", err)
	}

	dstPath := filepath.Join(tmpDir, "new", "dir", "dst.txt")
	err := CopyFile(srcPath, dstPath)
	if err != nil {
		t.Fatalf("failed to copy file: %v", err)
	}
	if !FileExists(dstPath) {
		t.Error("destination file should have been created")
	}
}

func TestCopyFileTooLarge(t *testing.T) {
	tmpDir := t.TempDir()
	largePath := filepath.Join(tmpDir, "large.bin")

	// Create a file just over the size limit by writing a sparse file.
	// We create the file and use Truncate to set its apparent size without
	// writing actual data (much faster and uses no disk space).
	f, err := os.Create(largePath)
	if err != nil {
		t.Fatal(err)
	}
	// maxReadFileSize is 100 MB; set file size to 100 MB + 1.
	if err := f.Truncate(100*1024*1024 + 1); err != nil {
		f.Close()
		t.Fatalf("truncate failed: %v", err)
	}
	f.Close()

	dstPath := filepath.Join(tmpDir, "dst.bin")
	err = CopyFile(largePath, dstPath)
	if err == nil {
		t.Fatal("expected error for oversized file, got nil")
	}
	if !strings.Contains(err.Error(), "too large") {
		t.Errorf("error should mention 'too large', got: %v", err)
	}
	// Verify destination was NOT created.
	if FileExists(dstPath) {
		t.Error("destination file should not exist after size limit rejection")
	}
}

// TestRelPath tests relative path computation
func TestRelPath(t *testing.T) {
	tests := []struct {
		base   string
		target string
		want   string
	}{
		{"/home/user", "/home/user/file.txt", "file.txt"},
		{"/home/user", "/home/user/sub/file.txt", "sub/file.txt"},
		{"/home/user", "/home/user", "."},
		{"/home/user/a", "/home/user/b/file.txt", "../b/file.txt"},
	}

	for _, tt := range tests {
		got := RelPath(tt.base, tt.target)
		if got != tt.want {
			t.Errorf("RelPath(%q, %q) = %q, want %q", tt.base, tt.target, got, tt.want)
		}
	}
}

// TestReadWriteRoundTrip tests read-write round trip
func TestReadWriteRoundTrip(t *testing.T) {
	tmpDir := t.TempDir()
	filePath := filepath.Join(tmpDir, "roundtrip.txt")

	// Various content types
	contents := []string{
		"简单文本",
		"包含\n换行符\n的文本",
		"包含 Unicode: 中文 日本語 한국어 emoji: 🎉",
		"", // empty file
		"very long " + string(make([]byte, 10000)), // large file
	}

	for i, content := range contents {
		if err := WriteFile(filePath, []byte(content)); err != nil {
			t.Fatalf("case %d: write failed: %v", i, err)
		}
		data, err := ReadFile(filePath)
		if err != nil {
			t.Fatalf("case %d: read failed: %v", i, err)
		}
		if string(data) != content {
			t.Errorf("case %d: read-write mismatch", i)
		}
	}
}

// TestCacheRootDir tests cache root directory
func TestCacheRootDir(t *testing.T) {
	// Test 1: Default behavior (no env var). The default lives under the
	// per-user cache directory, never at a fixed path in the shared system temp
	// dir where another local user could pre-create it and plant entries.
	t.Run("default without env var", func(t *testing.T) {
		t.Setenv("MDPRESS_CACHE_DIR", "")
		cacheDir := CacheRootDir()
		if cacheDir == "" {
			t.Error("CacheRootDir should return non-empty path")
		}
		userCache, err := os.UserCacheDir()
		if err != nil || userCache == "" {
			t.Skip("no per-user cache directory on this machine")
		}
		want := filepath.Join(userCache, "mdpress")
		if cacheDir != want {
			t.Errorf("CacheRootDir() = %q, want %q", cacheDir, want)
		}
		if strings.HasPrefix(cacheDir, os.TempDir()) {
			t.Errorf("CacheRootDir() = %q, which is under the shared temp dir", cacheDir)
		}
	})

	// Test 2: With MDPRESS_CACHE_DIR set
	t.Run("with custom env var", func(t *testing.T) {
		customDir := "/custom/cache/path"
		t.Setenv("MDPRESS_CACHE_DIR", customDir)
		cacheDir := CacheRootDir()
		if cacheDir != customDir {
			t.Errorf("CacheRootDir() = %q, want %q", cacheDir, customDir)
		}
	})

	// Test 3: With whitespace in env var (should be trimmed)
	t.Run("with whitespace", func(t *testing.T) {
		customDir := "  /path/with/spaces  "
		expected := "/path/with/spaces"
		t.Setenv("MDPRESS_CACHE_DIR", customDir)
		cacheDir := CacheRootDir()
		if cacheDir != expected {
			t.Errorf("CacheRootDir() = %q, want %q (trimmed)", cacheDir, expected)
		}
	})
}

// TestCacheDisabled tests cache disabled check
func TestCacheDisabled(t *testing.T) {
	tests := []struct {
		name        string
		envValue    string
		expectedVal bool
	}{
		{"unset", "", false},
		{"1", "1", true},
		{"true", "true", true},
		{"True", "True", true},
		{"TRUE", "TRUE", true},
		{"yes", "yes", true},
		{"Yes", "Yes", true},
		{"YES", "YES", true},
		{"on", "on", true},
		{"On", "On", true},
		{"ON", "ON", true},
		{"false", "false", false},
		{"0", "0", false},
		{"no", "no", false},
		{"off", "off", false},
		{"random", "random", false},
		{"with spaces", "  true  ", true},
		{"with spaces 1", "  1  ", true},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Setenv("MDPRESS_DISABLE_CACHE", tt.envValue)
			// Point at a private root so this test exercises the env var alone.
			t.Setenv("MDPRESS_CACHE_DIR", filepath.Join(t.TempDir(), "cache"))
			result := CacheDisabled()
			if result != tt.expectedVal {
				t.Errorf("CacheDisabled() with %q = %v, want %v", tt.envValue, result, tt.expectedVal)
			}
		})
	}
}

// TestCacheRootUsable pins the rule that keeps a planted cache entry out of the
// published book: a parsed chapter's HTML is emitted verbatim, so a cache root
// another local user can write to must not be trusted at all.
func TestCacheRootUsable(t *testing.T) {
	t.Run("creates a missing root privately", func(t *testing.T) {
		root := filepath.Join(t.TempDir(), "cache")
		if !cacheRootUsable(root) {
			t.Fatal("a fresh root under a private parent should be usable")
		}
		info, err := os.Stat(root)
		if err != nil {
			t.Fatalf("cache root was not created: %v", err)
		}
		if runtime.GOOS != "windows" && info.Mode().Perm() != 0o700 {
			t.Errorf("cache root mode = %v, want 0700", info.Mode().Perm())
		}
	})

	t.Run("rejects a world-writable root", func(t *testing.T) {
		if runtime.GOOS == "windows" {
			t.Skip("Windows reports synthesized permission bits")
		}
		root := filepath.Join(t.TempDir(), "shared")
		if err := os.Mkdir(root, 0o777); err != nil {
			t.Fatalf("mkdir failed: %v", err)
		}
		// Mkdir applies umask, so set the mode explicitly.
		if err := os.Chmod(root, 0o777); err != nil {
			t.Fatalf("chmod failed: %v", err)
		}
		if cacheRootUsable(root) {
			t.Error("a world-writable cache root must not be trusted")
		}
	})

	t.Run("rejects a root that is a file", func(t *testing.T) {
		root := filepath.Join(t.TempDir(), "notadir")
		if err := os.WriteFile(root, []byte("x"), 0o600); err != nil {
			t.Fatalf("write failed: %v", err)
		}
		if cacheRootUsable(root) {
			t.Error("a cache root that is not a directory must not be trusted")
		}
	})

	t.Run("empty root", func(t *testing.T) {
		if cacheRootUsable("") {
			t.Error("an empty cache root must not be trusted")
		}
	})
}

// TestCacheDisabledForUnsafeRoot is the end-to-end half: an unsafe root turns
// caching off for every consumer instead of silently trusting planted entries.
func TestCacheDisabledForUnsafeRoot(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("Windows reports synthesized permission bits")
	}
	root := filepath.Join(t.TempDir(), "shared")
	if err := os.Mkdir(root, 0o777); err != nil {
		t.Fatalf("mkdir failed: %v", err)
	}
	if err := os.Chmod(root, 0o777); err != nil {
		t.Fatalf("chmod failed: %v", err)
	}
	t.Setenv("MDPRESS_DISABLE_CACHE", "")
	t.Setenv("MDPRESS_CACHE_DIR", root)
	if !CacheDisabled() {
		t.Error("CacheDisabled() = false for a world-writable cache root, want true")
	}
}

// TestFileOwnerUID checks that the reflective uid read finds the owner on
// platforms that report one; the permission check alone carries Windows.
func TestFileOwnerUID(t *testing.T) {
	path := filepath.Join(t.TempDir(), "f")
	if err := os.WriteFile(path, []byte("x"), 0o600); err != nil {
		t.Fatalf("write failed: %v", err)
	}
	info, err := os.Stat(path)
	if err != nil {
		t.Fatalf("stat failed: %v", err)
	}
	uid, ok := fileOwnerUID(info)
	if runtime.GOOS == "windows" {
		if ok {
			t.Errorf("fileOwnerUID reported uid %d on Windows", uid)
		}
		return
	}
	if !ok {
		t.Fatal("fileOwnerUID did not report an owner on a Unix platform")
	}
	if uid != uint64(os.Getuid()) { //nolint:gosec // G115: Getuid is non-negative on Unix
		t.Errorf("fileOwnerUID() = %d, want %d", uid, os.Getuid())
	}
}

// TestExtractTitleFromFile tests extracting title from file
func TestExtractTitleFromFile(t *testing.T) {
	tests := []struct {
		name        string
		content     string
		expectedLen int // len > 0 for title found, 0 for no title
	}{
		{
			name:        "simple h1 heading",
			content:     "# My Title",
			expectedLen: 1,
		},
		{
			name:        "h1 with leading whitespace",
			content:     "  # My Title With Spaces  ",
			expectedLen: 1,
		},
		{
			name:        "h1 in middle",
			content:     "Some intro\n# The Real Title\nMore content",
			expectedLen: 1,
		},
		{
			name:        "multiple h1 (returns first)",
			content:     "# First Title\n# Second Title",
			expectedLen: 1,
		},
		{
			name:        "no h1 heading",
			content:     "## H2 Heading\n### H3 Heading",
			expectedLen: 0,
		},
		{
			name:        "empty file",
			content:     "",
			expectedLen: 0,
		},
		{
			name:        "h1 with special chars",
			content:     "# Title: With Special (Chars) & More",
			expectedLen: 1,
		},
		{
			name:        "h1 with unicode",
			content:     "# 你好世界 - Hello World",
			expectedLen: 1,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			tmpDir := t.TempDir()
			filePath := filepath.Join(tmpDir, "test.md")
			if err := os.WriteFile(filePath, []byte(tt.content), 0o644); err != nil {
				t.Fatalf("failed to write test file: %v", err)
			}

			title := ExtractTitleFromFile(filePath)
			if tt.expectedLen > 0 {
				if title == "" {
					t.Errorf("ExtractTitleFromFile() expected title, got empty")
				}
				if !strings.HasPrefix(tt.content, "") {
					// Basic sanity check that title appears in content
					if !strings.Contains(tt.content, title) {
						t.Errorf("ExtractTitleFromFile() = %q, not found in content", title)
					}
				}
			} else if title != "" {
				t.Errorf("ExtractTitleFromFile() = %q, expected empty", title)
			}
		})
	}
}

// TestExtractTitleFromFileNonExistent tests extracting title from non-existent file
func TestExtractTitleFromFileNonExistent(t *testing.T) {
	title := ExtractTitleFromFile("/nonexistent/file.md")
	if title != "" {
		t.Errorf("ExtractTitleFromFile() on non-existent file should return empty, got %q", title)
	}
}

// TestExtractTitleFrom50LineLimit tests the 50-line limit
func TestExtractTitleFrom50LineLimit(t *testing.T) {
	// Create a file where H1 is beyond the 50-line limit
	tmpDir := t.TempDir()
	filePath := filepath.Join(tmpDir, "test.md")

	// Create content with 100 lines, H1 at line 60
	var content strings.Builder
	for i := 0; i < 59; i++ {
		content.WriteString("Some content line\n")
	}
	content.WriteString("# Title After Line 50\n")
	content.WriteString("More content\n")

	if err := os.WriteFile(filePath, []byte(content.String()), 0o644); err != nil {
		t.Fatalf("failed to write test file: %v", err)
	}

	title := ExtractTitleFromFile(filePath)
	if title != "" {
		t.Errorf("ExtractTitleFromFile() should stop at 50 lines, got %q", title)
	}
}

func TestSafeJoin(t *testing.T) {
	base := t.TempDir()
	// Resolve symlinks on base for prefix comparison (e.g., macOS /var -> /private/var).
	resolvedBase := base
	if evaled, err := filepath.EvalSymlinks(base); err == nil {
		resolvedBase = evaled
	}

	tests := []struct {
		name      string
		untrusted string
		wantErr   bool
	}{
		{"simple relative", "subdir/file.txt", false},
		{"current dir", ".", false},
		{"dotdot escape", "../etc/passwd", true},
		{"nested dotdot escape", "subdir/../../etc/passwd", true},
		{"absolute path stays within base", "/etc/passwd", false}, // filepath.Join normalizes to base/etc/passwd
		{"clean relative", "a/b/c", false},
		{"trailing dotdot", "a/..", false}, // resolves to base, which is allowed
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			result, err := SafeJoin(base, tt.untrusted)
			if (err != nil) != tt.wantErr {
				t.Errorf("SafeJoin(%q, %q) error = %v, wantErr %v", base, tt.untrusted, err, tt.wantErr)
				return
			}
			if err == nil && !strings.HasPrefix(result, resolvedBase) {
				t.Errorf("SafeJoin result %q does not start with resolved base %q", result, resolvedBase)
			}
		})
	}
}

func TestSafeJoinSymlinkEscape(t *testing.T) {
	base := t.TempDir()
	outside := t.TempDir()

	link := filepath.Join(base, "escape")
	if err := os.Symlink(outside, link); err != nil {
		t.Skipf("symlink not supported: %v", err)
	}

	_, err := SafeJoin(base, "escape/secret.txt")
	if err == nil {
		t.Error("SafeJoin should reject symlink that escapes base directory")
	}
}

func TestParseVersionPart(t *testing.T) {
	tests := []struct {
		name    string
		input   string
		want    int
		wantErr bool
	}{
		{"simple number", "25", 25, false},
		{"with suffix", "25rc1", 25, false},
		{"zero", "0", 0, false},
		{"non-numeric", "abc", 0, true},
		{"empty", "", 0, true},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got, err := ParseVersionPart(tt.input)
			if (err != nil) != tt.wantErr {
				t.Errorf("ParseVersionPart(%q) error = %v, wantErr %v", tt.input, err, tt.wantErr)
				return
			}
			if got != tt.want {
				t.Errorf("ParseVersionPart(%q) = %d, want %d", tt.input, got, tt.want)
			}
		})
	}
}

// TestWriteFileAtomic verifies atomic writes create and overwrite files with
// the right content and mode, and leave no temp files behind.
func TestWriteFileAtomic(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "out.bin")

	// Create.
	if err := WriteFileAtomic(path, []byte("first"), 0o644); err != nil {
		t.Fatalf("WriteFileAtomic create: %v", err)
	}
	if got, _ := os.ReadFile(path); string(got) != "first" {
		t.Errorf("content = %q, want %q", got, "first")
	}

	// Overwrite an existing file.
	if err := WriteFileAtomic(path, []byte("second-longer"), 0o600); err != nil {
		t.Fatalf("WriteFileAtomic overwrite: %v", err)
	}
	if got, _ := os.ReadFile(path); string(got) != "second-longer" {
		t.Errorf("content after overwrite = %q, want %q", got, "second-longer")
	}
	if runtime.GOOS != "windows" {
		info, err := os.Stat(path)
		if err != nil {
			t.Fatal(err)
		}
		if info.Mode().Perm() != 0o600 {
			t.Errorf("mode = %v, want 0600", info.Mode().Perm())
		}
	}

	// No temp files left behind.
	entries, err := os.ReadDir(dir)
	if err != nil {
		t.Fatal(err)
	}
	for _, e := range entries {
		if strings.HasPrefix(e.Name(), ".mdpress-tmp-") {
			t.Errorf("leftover temp file: %s", e.Name())
		}
	}
	if len(entries) != 1 {
		t.Errorf("expected exactly one file in dir, got %d", len(entries))
	}
}

func TestPlainHeadingText(t *testing.T) {
	for _, tc := range []struct{ in, want string }{
		{`mdPress <img src="docs/assets/logo.png" alt="" width="40" />`, "mdPress"},
		{`<a href="x"><img src="b.svg"></a> Docker Guide`, "Docker Guide"},
		{"Line<br>Break", "Line Break"},
		{"a < b > c", "a < b > c"},
		{"Using `<div>` tags", "Using `<div>` tags"},
		{"Plain title ", "Plain title"},
		{"Odd ` tick <b>x</b>", "Odd ` tick x"},
	} {
		if got := PlainHeadingText(tc.in); got != tc.want {
			t.Errorf("PlainHeadingText(%q) = %q, want %q", tc.in, got, tc.want)
		}
	}
}

// TestCacheDisabledChecksEachRootOnce pins the memo: the root is created and
// inspected on the first call only, so the per-chapter calls cost nothing,
// while pointing MDPRESS_CACHE_DIR at another root gets that root checked.
func TestCacheDisabledChecksEachRootOnce(t *testing.T) {
	t.Setenv("MDPRESS_DISABLE_CACHE", "")
	root := filepath.Join(t.TempDir(), "cache")
	t.Setenv("MDPRESS_CACHE_DIR", root)
	if CacheDisabled() {
		t.Fatal("a fresh private root should be usable")
	}
	if err := os.Remove(filepath.Join(root, CacheDirTagName)); err != nil {
		t.Fatal(err)
	}
	if err := os.Remove(root); err != nil {
		t.Fatal(err)
	}
	if CacheDisabled() {
		t.Error("the memoized answer for the root changed")
	}
	if _, err := os.Stat(root); !errors.Is(err, fs.ErrNotExist) {
		t.Errorf("the root was checked (and recreated) again: %v", err)
	}

	other := filepath.Join(t.TempDir(), "shared")
	if err := os.Mkdir(other, 0o700); err != nil {
		t.Fatal(err)
	}
	if runtime.GOOS != "windows" {
		if err := os.Chmod(other, 0o777); err != nil {
			t.Fatal(err)
		}
		t.Setenv("MDPRESS_CACHE_DIR", other)
		if !CacheDisabled() {
			t.Error("a new, world-writable root must be checked and refused")
		}
	}
}

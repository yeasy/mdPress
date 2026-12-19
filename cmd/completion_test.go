package cmd

import (
	"bytes"
	"slices"
	"strings"
	"testing"

	"github.com/spf13/cobra"
	"github.com/yeasy/mdpress/internal/build"
)

// TestCompletionCmd_Creation tests that the completion command is properly created
func TestCompletionCmd_Creation(t *testing.T) {
	if completionCmd == nil {
		t.Fatal("completionCmd should not be nil")
	}

	if completionCmd.Use != "completion <shell>" {
		t.Errorf("completionCmd.Use should be 'completion <shell>', got %q", completionCmd.Use)
	}

	if completionCmd.Short != "Generate shell completion scripts" {
		t.Errorf("completionCmd.Short should be 'Generate shell completion scripts', got %q", completionCmd.Short)
	}

	if !strings.Contains(completionCmd.Long, "shell completion scripts") {
		t.Error("completionCmd.Long should contain 'shell completion scripts'")
	}
}

// TestCompletionCmd_SubcommandRegistration tests that all shell subcommands are properly registered
func TestCompletionCmd_SubcommandRegistration(t *testing.T) {
	subcommands := []struct {
		name string
		cmd  string
	}{
		{"bash", "bash"},
		{"zsh", "zsh"},
		{"fish", "fish"},
		{"powershell", "powershell"},
	}

	for _, sc := range subcommands {
		found := false
		for _, cmd := range completionCmd.Commands() {
			if strings.HasPrefix(cmd.Use, sc.cmd) {
				found = true
				break
			}
		}
		if !found {
			t.Errorf("completion command should have %s subcommand", sc.name)
		}
	}
}

// TestBashCompletionCmd_Creation tests that the bash subcommand is properly created
func TestBashCompletionCmd_Creation(t *testing.T) {
	if bashCompletionCmd == nil {
		t.Fatal("bashCompletionCmd should not be nil")
	}

	if bashCompletionCmd.Use != "bash" {
		t.Errorf("bashCompletionCmd.Use should be 'bash', got %q", bashCompletionCmd.Use)
	}

	if bashCompletionCmd.Short != "Generate bash completion script" {
		t.Errorf("bashCompletionCmd.Short should be 'Generate bash completion script', got %q", bashCompletionCmd.Short)
	}

	if !strings.Contains(bashCompletionCmd.Long, "bash") {
		t.Error("bashCompletionCmd.Long should mention bash")
	}
}

// TestZshCompletionCmd_Creation tests that the zsh subcommand is properly created
func TestZshCompletionCmd_Creation(t *testing.T) {
	if zshCompletionCmd == nil {
		t.Fatal("zshCompletionCmd should not be nil")
	}

	if zshCompletionCmd.Use != "zsh" {
		t.Errorf("zshCompletionCmd.Use should be 'zsh', got %q", zshCompletionCmd.Use)
	}

	if zshCompletionCmd.Short != "Generate zsh completion script" {
		t.Errorf("zshCompletionCmd.Short should be 'Generate zsh completion script', got %q", zshCompletionCmd.Short)
	}

	if !strings.Contains(zshCompletionCmd.Long, "zsh") {
		t.Error("zshCompletionCmd.Long should mention zsh")
	}
}

// TestFishCompletionCmd_Creation tests that the fish subcommand is properly created
func TestFishCompletionCmd_Creation(t *testing.T) {
	if fishCompletionCmd == nil {
		t.Fatal("fishCompletionCmd should not be nil")
	}

	if fishCompletionCmd.Use != "fish" {
		t.Errorf("fishCompletionCmd.Use should be 'fish', got %q", fishCompletionCmd.Use)
	}

	if fishCompletionCmd.Short != "Generate fish shell completion script" {
		t.Errorf("fishCompletionCmd.Short should be 'Generate fish shell completion script', got %q", fishCompletionCmd.Short)
	}

	if !strings.Contains(fishCompletionCmd.Long, "fish") {
		t.Error("fishCompletionCmd.Long should mention fish")
	}
}

// TestPowershellCompletionCmd_Creation tests that the powershell subcommand is properly created
func TestPowershellCompletionCmd_Creation(t *testing.T) {
	if powershellCompletionCmd == nil {
		t.Fatal("powershellCompletionCmd should not be nil")
	}

	if powershellCompletionCmd.Use != "powershell" {
		t.Errorf("powershellCompletionCmd.Use should be 'powershell', got %q", powershellCompletionCmd.Use)
	}

	if powershellCompletionCmd.Short != "Generate PowerShell completion script" {
		t.Errorf("powershellCompletionCmd.Short should be 'Generate PowerShell completion script', got %q", powershellCompletionCmd.Short)
	}

	if !strings.Contains(powershellCompletionCmd.Long, "PowerShell") {
		t.Error("powershellCompletionCmd.Long should mention PowerShell")
	}
}

// TestExecuteCompletion_Bash tests the executeCompletion function with bash shell
func TestExecuteCompletion_Bash(t *testing.T) {
	err := executeCompletion("bash")
	if err != nil {
		t.Fatalf("executeCompletion(\"bash\") should not error, got %v", err)
	}
}

// TestExecuteCompletion_Zsh tests the executeCompletion function with zsh shell
func TestExecuteCompletion_Zsh(t *testing.T) {
	err := executeCompletion("zsh")
	if err != nil {
		t.Fatalf("executeCompletion(\"zsh\") should not error, got %v", err)
	}
}

// TestExecuteCompletion_Fish tests the executeCompletion function with fish shell
func TestExecuteCompletion_Fish(t *testing.T) {
	err := executeCompletion("fish")
	if err != nil {
		t.Fatalf("executeCompletion(\"fish\") should not error, got %v", err)
	}
}

// TestExecuteCompletion_Powershell tests the executeCompletion function with powershell shell
func TestExecuteCompletion_Powershell(t *testing.T) {
	err := executeCompletion("powershell")
	if err != nil {
		t.Fatalf("executeCompletion(\"powershell\") should not error, got %v", err)
	}
}

// TestExecuteCompletion_InvalidShell tests the executeCompletion function with an invalid shell
func TestExecuteCompletion_InvalidShell(t *testing.T) {
	tests := []struct {
		name  string
		shell string
	}{
		{
			name:  "nonexistent shell",
			shell: "nonexistent",
		},
		{
			name:  "empty shell",
			shell: "",
		},
		{
			name:  "invalid shell name",
			shell: "ksh",
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			err := executeCompletion(tt.shell)
			if err == nil {
				t.Errorf("executeCompletion(%q) should error for invalid shell", tt.shell)
			}

			if !strings.Contains(err.Error(), "unsupported shell") {
				t.Errorf("error should mention unsupported shell, got: %v", err)
			}
		})
	}
}

// TestCompletionCmd_ExactArgsValidation tests that completion command requires exactly 1 argument.
// We use rootCmd.SetArgs to test through the real Cobra command tree.
func TestCompletionCmd_ExactArgsValidation(t *testing.T) {
	// A sibling test runs `completion --help`, which leaves completionCmd's
	// help flag set on the shared command tree; without this reset the
	// "invalid shell" case gets help text and a nil error on any repeat run.
	restoreGlobalFlags(t)

	tests := []struct {
		name    string
		args    []string
		wantErr bool
	}{
		{
			name:    "one valid argument",
			args:    []string{"completion", "bash"},
			wantErr: false,
		},
		{
			name:    "invalid shell",
			args:    []string{"completion", "nonexistent"},
			wantErr: true,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			rootCmd.SetArgs(tt.args)
			var out bytes.Buffer
			rootCmd.SetOut(&out)
			rootCmd.SetErr(&out)

			err := rootCmd.Execute()
			if (err != nil) != tt.wantErr {
				t.Errorf("rootCmd.Execute() with args %v should error=%v, got err=%v", tt.args, tt.wantErr, err)
			}
		})
	}
}

// TestBashCompletionCmd_HasNoDescriptionsFlag tests that bash completion has --no-descriptions flag
func TestBashCompletionCmd_HasNoDescriptionsFlag(t *testing.T) {
	flag := bashCompletionCmd.Flags().Lookup("no-descriptions")
	if flag == nil {
		t.Fatal("bash completion command should have --no-descriptions flag")
		return
	}

	if flag.DefValue != "false" {
		t.Errorf("--no-descriptions flag default should be 'false', got %q", flag.DefValue)
	}
}

// TestFishCompletionCmd_HasNoDescriptionsFlag tests that fish completion has --no-descriptions flag
func TestFishCompletionCmd_HasNoDescriptionsFlag(t *testing.T) {
	flag := fishCompletionCmd.Flags().Lookup("no-descriptions")
	if flag == nil {
		t.Fatal("fish completion command should have --no-descriptions flag")
		return
	}

	if flag.DefValue != "false" {
		t.Errorf("--no-descriptions flag default should be 'false', got %q", flag.DefValue)
	}
}

// TestZshCompletionCmd_NoDescriptionsFlag tests that zsh completion does not have --no-descriptions flag
func TestZshCompletionCmd_NoDescriptionsFlag(t *testing.T) {
	flag := zshCompletionCmd.Flags().Lookup("no-descriptions")
	if flag != nil {
		t.Error("zsh completion command should not have --no-descriptions flag (zsh doesn't support it)")
	}
}

// TestPowershellCompletionCmd_NoDescriptionsFlag tests that powershell completion does not have --no-descriptions flag
func TestPowershellCompletionCmd_NoDescriptionsFlag(t *testing.T) {
	flag := powershellCompletionCmd.Flags().Lookup("no-descriptions")
	if flag != nil {
		t.Error("powershell completion command should not have --no-descriptions flag (powershell doesn't support it)")
	}
}

// TestCompletionCmd_HelpOutput tests that completion command help output is correct.
// We use rootCmd.SetArgs to route through the real Cobra command tree.
func TestCompletionCmd_HelpOutput(t *testing.T) {
	rootCmd.SetArgs([]string{"completion", "--help"})
	var out bytes.Buffer
	rootCmd.SetOut(&out)
	rootCmd.SetErr(&out)

	if err := rootCmd.Execute(); err != nil {
		t.Fatalf("completion --help failed: %v", err)
	}

	output := out.String()
	checks := []string{
		"bash",
		"zsh",
		"fish",
		"powershell",
	}

	for _, check := range checks {
		if !strings.Contains(output, check) {
			t.Errorf("completion help should mention %q shell", check)
		}
	}
}

// TestCompletionCmd_SupportedShellsDocumented tests that all supported shells are documented in Long help
func TestCompletionCmd_SupportedShellsDocumented(t *testing.T) {
	requiredShells := map[string]bool{
		"bash":       false,
		"zsh":        false,
		"fish":       false,
		"powershell": false,
	}

	for shell := range requiredShells {
		if strings.Contains(completionCmd.Long, shell) {
			requiredShells[shell] = true
		}
	}

	for shell, found := range requiredShells {
		if !found {
			t.Errorf("completion command Long help should document %q shell", shell)
		}
	}
}

// TestExecuteCompletion_AllValidShells tests executeCompletion with all valid shells
func TestExecuteCompletion_AllValidShells(t *testing.T) {
	validShells := []string{"bash", "zsh", "fish", "powershell"}

	for _, shell := range validShells {
		t.Run(shell, func(t *testing.T) {
			err := executeCompletion(shell)
			if err != nil {
				t.Errorf("executeCompletion(%q) should not error, got %v", shell, err)
			}
		})
	}
}

// TestCompletionCmd_RunE tests that the completion command's RunE function calls executeCompletion.
// We use rootCmd.SetArgs to route through the real Cobra command tree.
func TestCompletionCmd_RunE(t *testing.T) {
	rootCmd.SetArgs([]string{"completion", "bash"})
	var out bytes.Buffer
	rootCmd.SetOut(&out)
	rootCmd.SetErr(&out)

	err := rootCmd.Execute()
	if err != nil {
		t.Errorf("completion bash should not error, got %v", err)
	}
}

// TestCompletionCmd_CaseInsensitiveShellDetection tests if shell detection is case-sensitive (as per implementation)
func TestCompletionCmd_CaseInsensitiveShellDetection(t *testing.T) {
	// The current implementation uses lowercase string matching via switch statement
	// Testing that uppercase shells don't match (as expected from the implementation)
	err := executeCompletion("BASH")
	if err == nil {
		t.Error("executeCompletion with uppercase 'BASH' should error")
	}

	if !strings.Contains(err.Error(), "unsupported shell") {
		t.Errorf("error should mention unsupported shell, got: %v", err)
	}
}

// clearHelpFlagState resets the --help/--version flags across the command
// tree. Cobra suppresses all completions for a command whose help flag is
// marked as set, and earlier tests in this package run commands with --help in
// the same process — something that cannot happen to a real one-shot CLI run.
func clearHelpFlagState(t *testing.T) {
	t.Helper()
	var reset func(cmd *cobra.Command)
	reset = func(cmd *cobra.Command) {
		for _, name := range []string{"help", "version"} {
			if flag := cmd.Flags().Lookup(name); flag != nil {
				flag.Changed = false
			}
		}
		for _, sub := range cmd.Commands() {
			reset(sub)
		}
	}
	reset(rootCmd)
}

// runShellCompletion drives the hidden "__complete" command cobra installs,
// which is exactly what an interactive shell calls, and returns the candidate
// values without their descriptions.
func runShellCompletion(t *testing.T, args ...string) []string {
	t.Helper()
	restoreGlobalFlags(t)
	clearHelpFlagState(t)

	var out bytes.Buffer
	rootCmd.SetOut(&out)
	rootCmd.SetErr(&out)
	rootCmd.SetArgs(append([]string{"__complete"}, args...))
	if err := rootCmd.Execute(); err != nil {
		t.Fatalf("__complete %v failed: %v", args, err)
	}

	var values []string
	for _, line := range strings.Split(out.String(), "\n") {
		// The trailing ":<directive>" line and its human-readable note are not
		// candidates.
		if line == "" || strings.HasPrefix(line, ":") || strings.HasPrefix(line, "Completion ended") {
			continue
		}
		value, _, _ := strings.Cut(line, "\t")
		values = append(values, value)
	}
	return values
}

// TestBuildFormatFlagCompletion covers the reported gap: completing --format
// offered nothing at all and fell back to file names, none of which are valid
// format values.
func TestBuildFormatFlagCompletion(t *testing.T) {
	got := runShellCompletion(t, "build", "--format", "")
	want := []string{"pdf", "html", "site", "epub", "typst", "all"}
	if len(got) != len(want) {
		t.Fatalf("--format completion returned %v, want %v", got, want)
	}
	for i, value := range want {
		if got[i] != value {
			t.Errorf("--format completion[%d] = %q, want %q (full list: %v)", i, got[i], value, got)
		}
	}
}

// TestBuildFormatFlagCompletionIsCommaAware verifies completion keeps working
// after a comma, since --format takes a list.
func TestBuildFormatFlagCompletionIsCommaAware(t *testing.T) {
	got := runShellCompletion(t, "build", "--format", "pdf,")
	for _, value := range got {
		if !strings.HasPrefix(value, "pdf,") {
			t.Errorf("completion %q should extend the list the user already typed", value)
		}
		if value == "pdf,pdf" {
			t.Error("completion should not offer a format that is already in the list")
		}
	}
	if len(got) == 0 {
		t.Error("completing after a comma returned no candidates")
	}
}

// TestBuildFormatCompletionMatchesValidation guards the two lists against
// drifting apart: every completed value (except the "all" alias) must survive
// the build command's own format validation.
func TestBuildFormatCompletionMatchesValidation(t *testing.T) {
	for _, value := range build.SupportedFormats() {
		if value == "all" {
			continue
		}
		formats, err := build.ParseFormats(value)
		if err != nil || len(formats) != 1 || formats[0] != value {
			t.Errorf("completed format %q is not accepted by ParseFormats: %v (%v)", value, formats, err)
		}
	}
}

// TestThemesShowArgCompletion covers `themes show <TAB>`, which offered file
// names instead of the theme names the command accepts.
func TestThemesShowArgCompletion(t *testing.T) {
	got := runShellCompletion(t, "themes", "show", "")
	for _, want := range []string{"technical", "elegant", "minimal"} {
		if !slices.Contains(got, want) {
			t.Errorf("themes show completion %v is missing %q", got, want)
		}
	}
}

// TestConfigShowFormatCompletion verifies the new command completes its own
// encodings rather than file names.
func TestConfigShowFormatCompletion(t *testing.T) {
	got := runShellCompletion(t, "config", "show", "--format", "")
	want := []string{"yaml", "json"}
	if !slices.Equal(got, want) {
		t.Errorf("config show --format completion = %v, want %v", got, want)
	}
}

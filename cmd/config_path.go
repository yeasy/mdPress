package cmd

import "github.com/yeasy/mdpress/internal/build"

// configExplicitlySet reports whether the user passed --config.
//
// It asks cobra whether the flag was seen on the command line rather than
// comparing cfgFile against the flag default: `--config book.yaml ./docs` used
// to be indistinguishable from omitting the flag, so it took the implicit
// branch and quietly built ./docs's auto-discovered book instead of the
// book.yaml the user pointed at — a different book, exit code 0, no warning.
func configExplicitlySet() bool {
	if f := rootCmd.PersistentFlags().Lookup("config"); f != nil && f.Changed {
		return true
	}
	// Fall back to the value for callers that set cfgFile directly rather than
	// through flag parsing (tests, and any future embedding of the commands).
	return cfgFile != "" && cfgFile != build.DefaultConfigName
}

// commandConfigFile is the --config flag as a build reads it.
func commandConfigFile() build.ConfigFile {
	return build.ConfigFile{Path: cfgFile, Explicit: configExplicitlySet()}
}

// resolveConfigPath decides which config file a command should load; see
// build.ConfigFile.Resolve.
func resolveConfigPath(workDir string) (path string, allowDiscovery bool) {
	return commandConfigFile().Resolve(workDir)
}

//go:build !darwin

package output

import "os"

func clonePreviewFile(*os.Root, string, string, []byte) bool { return false }

func cloneOpened(*os.File, string) bool { return false }

func cloneSourceFile(string, string, []byte) bool { return false }

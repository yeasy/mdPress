package tests

import (
	"os"
	"testing"
)

// These tests start mdpress and the install script as programs of their own,
// so "go test" cannot tell when a result is out of date. scripts/code-key.sh
// sums up the files behind them. Go keeps a result for each value of a variable
// that a test reads, and so runs these again whenever one of the files changes.
func TestMain(m *testing.M) {
	_ = os.Getenv("MDPRESS_CODE_KEY")
	os.Exit(m.Run())
}

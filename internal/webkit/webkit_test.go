package webkit

import "testing"

func TestHelperPath(t *testing.T) {
	t.Setenv(HelperEnv, "off")
	if path := HelperPath(); path != "" {
		t.Fatalf("off must turn the helper off, got %q", path)
	}
	t.Setenv(HelperEnv, "/opt/helper")
	if path := HelperPath(); path != "/opt/helper" {
		t.Fatalf("the environment names the helper, got %q", path)
	}
	t.Setenv(HelperEnv, "")
	// The test binary has no helper beside it.
	if path := HelperPath(); path != "" {
		t.Fatalf("no helper beside the executable, got %q", path)
	}
}

import subprocess
import sys
import tempfile
import unittest
from pathlib import Path

from check_coverage import changed_lines, coverage, report, require_same_blocks


def profile(hits):
    return ("mode: atomic\n"
            f"github.com/yeasy/mdpress/main.go:1.1,{hits}.2 {hits} 1\n"
            f"github.com/yeasy/mdpress/main.go:{hits+1}.1,100.2 {100-hits} 0\n")


class CoverageTest(unittest.TestCase):
    def test_project_limit(self):
        self.assertFalse(report(profile(79), profile(80))[1])
        self.assertTrue(report(profile(78), profile(80))[1])

    def test_patch_limit_even_when_project_improves(self):
        diff = "+++ b/main.go\n@@ -0,0 +51,20 @@\n"
        self.assertFalse(report(profile(63), profile(60), diff)[1])
        self.assertTrue(report(profile(62), profile(60), diff)[1])

    def test_new_files_deletions_and_single_lines(self):
        diff = ("+++ b/cmd/new.go\n@@ -0,0 +1,2 @@\n"
                "+++ b/main.go\n@@ -3,2 +2,0 @@\n@@ -9 +7 @@ func f()\n")
        self.assertEqual(changed_lines(diff), {("cmd/new.go", 1), ("cmd/new.go", 2), ("main.go", 7)})

    def test_overlapping_blocks_and_exclusive_end(self):
        data = ("mode: atomic\n"
                "github.com/yeasy/mdpress/main.go:1.1,1.3 1 1\n"
                "github.com/yeasy/mdpress/main.go:1.3,3.1 2 0\n")
        _, patch = coverage(data, {("main.go", n) for n in (1, 2, 3)})
        self.assertEqual(patch, {("main.go", 1): True, ("main.go", 2): False})

    def test_missing_or_malformed_profiles_fail(self):
        for invalid in ("", "mode: atomic\n", "mode: atomic\nbroken"):
            with self.assertRaises(ValueError):
                report(profile(70), invalid)


class BaseCoverageTest(unittest.TestCase):
    def measure(self, root):
        return subprocess.run(
            [sys.executable, str(Path(__file__).with_name("check_coverage.py")),
             "--measure-base", str(root), str(root / "base.txt")],
            capture_output=True, text=True,
        )

    def test_red_base_keeps_real_hits_and_thresholds(self):
        with tempfile.TemporaryDirectory() as tmp:
            root = Path(tmp)
            (root / "go.mod").write_text("module github.com/yeasy/mdpress\n\ngo 1.26\n")
            (root / "main.go").write_text("package sample\nfunc Answer() int { return 42 }\n")
            (root / "main_test.go").write_text(
                'package sample\nimport "testing"\n'
                'func TestOld(t *testing.T) { if Answer() != 41 { t.Error("old assertion") } }\n'
            )
            base = root / "base.txt"
            result = self.measure(root)
            self.assertEqual(result.returncode, 0, result.stdout + result.stderr)
            self.assertIn("::warning::Base tests failed", result.stdout)
            self.assertEqual(coverage(base.read_text())[0], 1)
            self.assertTrue(report(profile(98), base.read_text())[1])

    def test_broken_base_build_is_fatal(self):
        with tempfile.TemporaryDirectory() as tmp:
            root = Path(tmp)
            (root / "go.mod").write_text("module github.com/yeasy/mdpress\n\ngo 1.26\n")
            (root / "main.go").write_text("package sample\nfunc Answer() int { return missing }\n")
            result = self.measure(root)
            self.assertNotEqual(result.returncode, 0)
            self.assertIn("undefined: missing", result.stdout + result.stderr)
            self.assertNotIn("::warning::", result.stdout)

    def test_only_hit_counts_and_order_may_differ(self):
        mode, a, b = profile(80).splitlines()
        inventory = "\n".join([mode, b, a[:-1] + "0"])
        require_same_blocks(profile(80), inventory)
        for bad in (a, a + "\n" + a, b + "\n" + a + "\n" + a, "bad data"):
            with self.subTest(records=bad), self.assertRaises(ValueError):
                require_same_blocks(mode + "\n" + bad, inventory)

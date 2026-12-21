import unittest

from check_coverage import changed_lines, coverage, report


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

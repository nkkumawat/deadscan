package main

import (
	"bytes"
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func fixture(name string) string { return filepath.Join("..", "..", "testdata", name) }

// runCLI runs the command and returns its exit code and output.
func runCLI(t *testing.T, args ...string) (code int, stdout, stderr string) {
	t.Helper()
	var out, errb bytes.Buffer
	code = run(context.Background(), args, &out, &errb)
	return code, out.String(), errb.String()
}

func TestTextOutput(t *testing.T) {
	code, out, _ := runCLI(t, "-C", fixture("workspace"))
	want := strings.Join([]string{
		"app/main.go:9:6: unreachable-func: example.com/ws/app.appDead (unreachable from any root)",
		"lib/lib.go:8:7: can-unexport: example.com/ws/lib.Limit (exported, but referenced only inside package lib)",
		"lib/lib.go:13:6: unreachable-func: example.com/ws/lib.Unused (unreachable from any root)",
		"lib/lib.go:16:6: unused-type: example.com/ws/lib.UnusedType (never referenced)",
		"",
	}, "\n")
	if code != 1 || out != want {
		t.Errorf("exit %d, output:\n%s\nwant exit 1 and:\n%s", code, out, want)
	}
}

func TestPackagesAndKinds(t *testing.T) {
	code, out, _ := runCLI(t, "-C", fixture("workspace"), "--kinds", "unused-type, can-unexport", "./lib/...")
	if code != 1 || strings.Count(out, "\n") != 2 || strings.Contains(out, "unreachable-func") {
		t.Errorf("exit %d, output:\n%s", code, out)
	}
	// Nothing left to report: exit 0.
	code, out, _ = runCLI(t, "-C", fixture("workspace"), "--kinds", "unused-var")
	if code != 0 || out != "" {
		t.Errorf("exit %d, output %q; want 0 and no output", code, out)
	}
}

func TestBaseline(t *testing.T) {
	// The checked-in baseline accepts two of the three findings.
	code, out, _ := runCLI(t, "-C", fixture("baseline"), "--baseline", filepath.Join(fixture("baseline"), "baseline.txt"))
	if code != 1 || strings.Count(out, "\n") != 1 || !strings.Contains(out, "example.com/baseline.newDead") {
		t.Errorf("exit %d, output:\n%s", code, out)
	}

	// A freshly written baseline accepts everything.
	file := filepath.Join(t.TempDir(), "baseline.txt")
	code, out, stderr := runCLI(t, "-C", fixture("baseline"), "--baseline", file, "--write-baseline")
	if code != 0 || out != "" || !strings.Contains(stderr, "wrote 3 finding(s)") {
		t.Fatalf("write-baseline: exit %d, stdout %q, stderr %q", code, out, stderr)
	}
	data, err := os.ReadFile(file)
	if err != nil {
		t.Fatal(err)
	}
	want := "# deadscan baseline: findings listed here are not reported.\n" +
		"unreachable-func example.com/baseline.newDead\n" +
		"unreachable-func example.com/baseline.oldDead\n" +
		"unused-type example.com/baseline.Old\n"
	if string(data) != want {
		t.Errorf("baseline file:\n%s\nwant:\n%s", data, want)
	}
	code, out, _ = runCLI(t, "-C", fixture("baseline"), "--baseline", file)
	if code != 0 || out != "" {
		t.Errorf("with full baseline: exit %d, output %q", code, out)
	}
}

func TestFormats(t *testing.T) {
	code, out, _ := runCLI(t, "-C", fixture("baseline"), "--format", "json")
	var findings []map[string]any
	if err := json.Unmarshal([]byte(out), &findings); err != nil {
		t.Fatalf("json output: %v\n%s", err, out)
	}
	if code != 1 || len(findings) != 3 || findings[0]["file"] != "main.go" || findings[0]["kind"] != "unreachable-func" {
		t.Errorf("exit %d, findings %v", code, findings)
	}

	code, out, _ = runCLI(t, "-C", fixture("baseline"), "--format", "sarif")
	var log struct {
		Version string
		Runs    []struct{ Results []map[string]any }
	}
	if err := json.Unmarshal([]byte(out), &log); err != nil {
		t.Fatalf("sarif output: %v\n%s", err, out)
	}
	if code != 1 || log.Version != "2.1.0" || len(log.Runs) != 1 || len(log.Runs[0].Results) != 3 {
		t.Errorf("exit %d, log %+v", code, log)
	}
}

func TestVariantFlags(t *testing.T) {
	const fallback = "example.com/buildtag.fallbackHelper"
	_, out, _ := runCLI(t, "-C", fixture("buildtag"), "--tags", "feature")
	if !strings.Contains(out, fallback) {
		t.Errorf("--tags feature should report %s:\n%s", fallback, out)
	}
	_, out, _ = runCLI(t, "-C", fixture("buildtag"), "--tags", "feature", "--tags", "")
	if strings.Contains(out, fallback) || !strings.Contains(out, "deadEverywhere") {
		t.Errorf("two tag sets:\n%s", out)
	}
	_, out, _ = runCLI(t, "-C", fixture("platform"), "--platform", "linux/amd64", "--platform", "windows/amd64")
	if strings.Contains(out, "Helper") || !strings.Contains(out, "linuxDead") {
		t.Errorf("two platforms:\n%s", out)
	}
}

func TestTestAndPublicFlags(t *testing.T) {
	_, out, _ := runCLI(t, "-C", fixture("tests"), "--test")
	if strings.Contains(out, "onlyInTests") || !strings.Contains(out, "unusedTestHelper") {
		t.Errorf("--test:\n%s", out)
	}
	_, out, _ = runCLI(t, "-C", fixture("public"), "--public", "example.com/public/api")
	if strings.Contains(out, "api.Exported") || !strings.Contains(out, "impl.Unused") {
		t.Errorf("--public:\n%s", out)
	}
}

func TestErrors(t *testing.T) {
	for _, args := range [][]string{
		{"-C", fixture("broken")},
		{"-C", fixture("basic"), "--format", "xml"},
		{"-C", fixture("basic"), "--kinds", "bogus"},
		{"-C", fixture("basic"), "--platform", "linux"},
		{"-C", fixture("basic"), "--write-baseline"},
		{"-C", fixture("basic"), "--baseline", filepath.Join(t.TempDir(), "missing.txt")},
		{"-C", filepath.Join(t.TempDir(), "missing")},
		{"--no-such-flag"},
	} {
		code, out, stderr := runCLI(t, args...)
		if code != 2 || out != "" || stderr == "" {
			t.Errorf("%v: exit %d, stdout %q, stderr %q; want exit 2 with a message on stderr", args, code, out, stderr)
		}
	}
	if code, _, stderr := runCLI(t, "-h"); code != 0 || !strings.Contains(stderr, "usage: deadscan") {
		t.Errorf("-h: exit %d, stderr %q", code, stderr)
	}
}

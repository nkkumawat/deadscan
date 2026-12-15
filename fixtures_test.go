package deadscan

import (
	"bufio"
	"context"
	"fmt"
	"io/fs"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"sort"
	"strings"
	"testing"

	"github.com/nkkumawat/deadscan/report"
)

// fixtureConfigs holds the configuration of the fixtures that need one.
// Every other directory under testdata is analysed with the zero Config.
var fixtureConfigs = map[string]Config{
	"buildtag":     {BuildTags: [][]string{nil, {"feature"}}},
	"platform":     {GOOSARCH: []string{"linux/amd64", "windows/amd64"}},
	"tests":        {Tests: true},
	"public":       {Public: []string{"example.com/public/api"}},
	"genericiface": {Public: []string{"example.com/genericiface"}},
}

// skipFixtures are directories under testdata that are not scenarios.
var skipFixtures = map[string]string{
	"broken": "does not type-check on purpose; see TestBrokenPackage",
}

var wantRE = regexp.MustCompile(`// want (.+)$`)

// wants collects the expectations of a fixture: "file:line: kind" for
// every kind listed in a "// want kind..." comment.
func wants(t *testing.T, dir string) []string {
	t.Helper()
	var out []string
	err := filepath.WalkDir(dir, func(path string, d fs.DirEntry, err error) error {
		if err != nil || d.IsDir() || !strings.HasSuffix(path, ".go") {
			return err
		}
		f, err := os.Open(path)
		if err != nil {
			return err
		}
		defer f.Close()
		rel, _ := filepath.Rel(dir, path)
		sc := bufio.NewScanner(f)
		for line := 1; sc.Scan(); line++ {
			m := wantRE.FindStringSubmatch(sc.Text())
			if m == nil {
				continue
			}
			for _, kind := range strings.Fields(m[1]) {
				if _, err := report.ParseKind(kind); err != nil {
					t.Errorf("%s:%d: %v", rel, line, err)
				}
				out = append(out, fmt.Sprintf("%s:%d: %s", filepath.ToSlash(rel), line, kind))
			}
		}
		return sc.Err()
	})
	if err != nil {
		t.Fatal(err)
	}
	sort.Strings(out)
	return out
}

// got renders findings in the format of wants.
func got(t *testing.T, dir string, fs []Finding) []string {
	t.Helper()
	root, err := filepath.EvalSymlinks(dir)
	if err != nil {
		t.Fatal(err)
	}
	var out []string
	for _, f := range fs {
		rel, err := filepath.Rel(root, f.Pos.Filename)
		if err != nil {
			t.Fatal(err)
		}
		out = append(out, fmt.Sprintf("%s:%d: %s", filepath.ToSlash(rel), f.Pos.Line, f.Kind))
	}
	sort.Strings(out)
	return out
}

func fixtureDir(t *testing.T, name string) string {
	t.Helper()
	dir, err := filepath.Abs(filepath.Join("testdata", name))
	if err != nil {
		t.Fatal(err)
	}
	return dir
}

// analyzeFixture runs Analyze on a fixture with the given configuration.
func analyzeFixture(t *testing.T, name string, cfg Config) []Finding {
	t.Helper()
	cfg.Dir = fixtureDir(t, name)
	fs, err := Analyze(context.Background(), cfg)
	if err != nil {
		t.Fatal(err)
	}
	return fs
}

func haveCgo() bool {
	out, err := exec.Command("go", "env", "CGO_ENABLED", "CC").Output()
	if err != nil {
		return false
	}
	fields := strings.Fields(string(out))
	if len(fields) < 2 || fields[0] != "1" {
		return false
	}
	_, err = exec.LookPath(fields[1])
	return err == nil
}

// TestFixtures analyses every module under testdata and requires the
// findings to be exactly those marked by "// want" comments.
func TestFixtures(t *testing.T) {
	entries, err := os.ReadDir("testdata")
	if err != nil {
		t.Fatal(err)
	}
	ran := 0
	for _, e := range entries {
		name := e.Name()
		if !e.IsDir() || skipFixtures[name] != "" {
			continue
		}
		ran++
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			if name == "cgo" && !haveCgo() {
				t.Skip("cgo is not available")
			}
			fs := analyzeFixture(t, name, fixtureConfigs[name])
			dir := fixtureDir(t, name)
			want, have := wants(t, dir), got(t, dir, fs)
			if strings.Join(want, "\n") == strings.Join(have, "\n") {
				return
			}
			wantSet, haveSet := map[string]bool{}, map[string]bool{}
			for _, w := range want {
				wantSet[w] = true
			}
			for _, h := range have {
				haveSet[h] = true
			}
			for _, h := range have {
				if !wantSet[h] {
					t.Errorf("unexpected finding  %s", h)
				}
			}
			for _, w := range want {
				if !haveSet[w] {
					t.Errorf("missing finding     %s", w)
				}
			}
			for _, f := range fs {
				t.Logf("reported: %s:%d: %s: %s (%s)", filepath.Base(f.Pos.Filename), f.Pos.Line, f.Kind, f.Name, f.Reason)
			}
		})
	}
	if ran < 20 {
		t.Errorf("only %d fixtures found under testdata", ran)
	}
}

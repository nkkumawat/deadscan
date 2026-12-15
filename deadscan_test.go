package deadscan

import (
	"context"
	"io/fs"
	"os"
	"path/filepath"
	"reflect"
	"regexp"
	"strings"
	"testing"
)

// names indexes findings as "kind name", with the module prefix
// "example.com/" removed from the name.
func names(fs []Finding) map[string]bool {
	out := map[string]bool{}
	for _, f := range fs {
		out[string(f.Kind)+" "+strings.TrimPrefix(f.Name, "example.com/")] = true
	}
	return out
}

func expect(t *testing.T, fs []Finding, present, absent []string) {
	t.Helper()
	got := names(fs)
	for _, p := range present {
		if !got[p] {
			t.Errorf("missing finding: %s", p)
		}
	}
	for _, a := range absent {
		if got[a] {
			t.Errorf("unexpected finding: %s", a)
		}
	}
	if t.Failed() {
		for k := range got {
			t.Logf("reported: %s", k)
		}
	}
}

// TestSelf runs deadscan on its own source. The root package and report
// are its public API; everything else is judged by use, tests included.
func TestSelf(t *testing.T) {
	fs, err := Analyze(context.Background(), Config{
		Dir:   ".",
		Tests: true,
		Public: []string{
			"github.com/nkkumawat/deadscan",
			"github.com/nkkumawat/deadscan/report",
		},
	})
	if err != nil {
		t.Fatal(err)
	}
	for _, f := range fs {
		t.Errorf("%s:%d: %s: %s (%s)", f.Pos.Filename, f.Pos.Line, f.Kind, f.Name, f.Reason)
	}
}

func TestBrokenPackage(t *testing.T) {
	_, err := Analyze(context.Background(), Config{Dir: fixtureDir(t, "broken")})
	if err == nil || !strings.Contains(err.Error(), "undefined") {
		t.Fatalf("want a type error, got %v", err)
	}
}

func TestBadConfig(t *testing.T) {
	if _, err := Analyze(context.Background(), Config{Dir: fixtureDir(t, "basic"), GOOSARCH: []string{"linux"}}); err == nil {
		t.Error("want an error for a malformed platform")
	}
	if _, err := Analyze(context.Background(), Config{Dir: filepath.Join(t.TempDir(), "missing")}); err == nil {
		t.Error("want an error for a missing directory")
	}
}

func TestCancelled(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	if _, err := Analyze(ctx, Config{Dir: fixtureDir(t, "basic")}); err == nil {
		t.Error("want an error from a cancelled context")
	}
}

// A declaration is reported only if it is dead in every analysed tag set.
func TestBuildTagVariants(t *testing.T) {
	t.Parallel()
	const feature, fallback = "unreachable-func buildtag.featureHelper", "unreachable-func buildtag.fallbackHelper"
	const featureDead = "unreachable-func buildtag.featureDead"

	fs := analyzeFixture(t, "buildtag", Config{})
	expect(t, fs, []string{feature}, []string{fallback, featureDead})

	fs = analyzeFixture(t, "buildtag", Config{BuildTags: [][]string{{"feature"}}})
	expect(t, fs, []string{fallback, featureDead}, []string{feature})

	fs = analyzeFixture(t, "buildtag", Config{BuildTags: [][]string{{}, {"feature"}}})
	expect(t, fs, []string{featureDead}, []string{feature, fallback})
}

// A declaration is reported only if it is dead on every analysed platform.
func TestPlatformVariants(t *testing.T) {
	t.Parallel()
	const linux, windows = "unreachable-func platform.linuxHelper", "unreachable-func platform.windowsHelper"

	fs := analyzeFixture(t, "platform", Config{GOOSARCH: []string{"linux/amd64"}})
	expect(t, fs, []string{windows, "unreachable-func platform.linuxDead"}, []string{linux})

	fs = analyzeFixture(t, "platform", Config{GOOSARCH: []string{"windows/amd64"}})
	expect(t, fs, []string{linux}, []string{windows, "unreachable-func platform.linuxDead"})
}

// Without Tests, test files are not loaded: code used only by tests is
// dead, and nothing in a test file is reported.
func TestWithoutTests(t *testing.T) {
	t.Parallel()
	fs := analyzeFixture(t, "tests", Config{})
	expect(t, fs,
		[]string{"unreachable-func tests.onlyInTests", "unreachable-func tests.Exported", "unreachable-func tests.dead"},
		[]string{"unreachable-func tests.unusedTestHelper"})
	for _, f := range fs {
		if strings.HasSuffix(f.Pos.Filename, "_test.go") {
			t.Errorf("finding in a test file: %v", f)
		}
	}
}

// Without Public, the exported API of a library is unused code.
func TestApplicationMode(t *testing.T) {
	t.Parallel()
	fs := analyzeFixture(t, "public", Config{})
	expect(t, fs, []string{
		"unreachable-func public/api.Exported",
		"unreachable-func public/api.Client.Do",
		"unused-type public/api.Client",
		"unused-const public/api.Version",
		"unreachable-func public/internal/impl.Used",
	}, nil)
}

// Patterns choose what is reported, not what is analysed.
func TestPatterns(t *testing.T) {
	t.Parallel()
	all := []string{
		"unreachable-func ws/app.appDead",
		"unreachable-func ws/lib.Unused",
		"unused-type ws/lib.UnusedType",
		"can-unexport ws/lib.Limit",
	}
	for _, tt := range []struct {
		patterns []string
		want     []string
	}{
		{nil, all},
		{[]string{"./..."}, all},
		{[]string{"./lib/..."}, all[1:]},
		{[]string{"./app"}, all[:1]},
		{[]string{"example.com/ws/lib"}, all[1:]},
		{[]string{"example.com/..."}, all},
		{[]string{"./nothing/..."}, nil},
	} {
		fs := analyzeFixture(t, "workspace", Config{Patterns: tt.patterns})
		if len(fs) != len(tt.want) {
			t.Errorf("patterns %v: got %d findings, want %d", tt.patterns, len(fs), len(tt.want))
		}
		expect(t, fs, tt.want, nil)
	}
}

func TestFindingDetails(t *testing.T) {
	t.Parallel()
	fs := analyzeFixture(t, "basic", Config{})
	byName := map[string]Finding{}
	for _, f := range fs {
		byName[f.Name] = f
	}
	f, ok := byName["example.com/basic.usedType.deadMethod"]
	if !ok {
		t.Fatalf("method finding missing: %v", fs)
	}
	if f.Kind != UnreachableFunc || f.Package != "example.com/basic" || f.Reason == "" ||
		filepath.Base(f.Pos.Filename) != "main.go" || !filepath.IsAbs(f.Pos.Filename) ||
		f.Pos.Line != 35 || f.Pos.Column != 17 {
		t.Errorf("unexpected finding: %+v", f)
	}
	if r := byName["example.com/basic.unusedConst"].Reason; r != "never referenced" {
		t.Errorf("unusedConst reason = %q", r)
	}
	if r := byName["example.com/basic.onlyFromDead"].Reason; r != "referenced only by dead code" {
		t.Errorf("onlyFromDead reason = %q", r)
	}

	// Initializers with calls are flagged in the reason.
	fs = analyzeFixture(t, "initializers", Config{})
	for _, f := range fs {
		if f.Kind == UnusedVar && !strings.Contains(f.Reason, "side effects") {
			t.Errorf("reason should warn about the initializer: %q", f.Reason)
		}
	}
}

func TestDeterministic(t *testing.T) {
	t.Parallel()
	a := analyzeFixture(t, "overexport", Config{})
	b := analyzeFixture(t, "overexport", Config{})
	if !reflect.DeepEqual(a, b) {
		t.Errorf("two runs differ:\n%v\n%v", a, b)
	}
	for i := 1; i < len(a); i++ {
		p, q := a[i-1].Pos, a[i].Pos
		if p.Filename > q.Filename || p.Filename == q.Filename && p.Line > q.Line {
			t.Errorf("findings not sorted: %v before %v", p, q)
		}
	}
}

// mutate copies a fixture to a temporary directory and applies edit to
// every file. edit returns the new content, or keep=false to delete it.
func mutate(t *testing.T, name string, edit func(rel, src string) (out string, keep bool)) string {
	t.Helper()
	src := fixtureDir(t, name)
	dst := filepath.Join(t.TempDir(), name)
	err := filepath.WalkDir(src, func(path string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		rel, _ := filepath.Rel(src, path)
		if d.IsDir() {
			return os.MkdirAll(filepath.Join(dst, rel), 0o755)
		}
		data, err := os.ReadFile(path)
		if err != nil {
			return err
		}
		out, keep := edit(filepath.ToSlash(rel), string(data))
		if !keep {
			return nil
		}
		return os.WriteFile(filepath.Join(dst, rel), []byte(out), 0o644)
	})
	if err != nil {
		t.Fatal(err)
	}
	return dst
}

func replace(old, new string) func(rel, src string) (string, bool) {
	return func(_, src string) (string, bool) { return strings.ReplaceAll(src, old, new), true }
}

func replaceRE(re, new string) func(rel, src string) (string, bool) {
	r := regexp.MustCompile(re)
	return func(_, src string) (string, bool) { return r.ReplaceAllString(src, new), true }
}

// TestSuppressionsAreLoadBearing removes, from a copy of a fixture, the
// one thing a suppression rule keys on, and requires the declarations it
// protected to be reported. Together with TestFixtures this shows that
// each rule, and nothing else, is what keeps them quiet.
func TestSuppressionsAreLoadBearing(t *testing.T) {
	tests := []struct {
		rule    string
		fixture string
		edit    func(rel, src string) (string, bool)
		appear  []string
	}{
		{"S1 generated file", "generated",
			replace("// Code generated by fixturegen. DO NOT EDIT.", "// Written by hand."),
			[]string{"unreachable-func generated.generatedDead", "unreachable-func generated.helperForGenerated",
				"unused-type generated.GeneratedType", "unused-const generated.generatedConst"}},
		{"S2 marker method", "iface",
			replaceRE(`(?m)^\tisShape\(\).*\n`, ""),
			[]string{"unreachable-func iface.square.isShape", "unreachable-func iface.base.isShape"}},
		{"S2 type assertion", "iface",
			replace("_, ok := v.(tagged)", "ok := v != nil"),
			[]string{"unreachable-func iface.item.tag", "unused-type iface.tagged"}},
		{"S2 compile-time assertion", "blank",
			replaceRE(`(?m)^var _ checker = .*\n`, ""),
			[]string{"unreachable-func blank.impl.check", "unreachable-func blank.ptrImpl.check",
				"unused-type blank.impl", "unused-type blank.ptrImpl"}},
		{"S3 type constraint", "generics",
			replace("func count[T marked]", "func count[T any]"),
			[]string{"unreachable-func generics.token.mark"}},
		{"S4 reflection on methods", "markers",
			replace("fmt.Println(service{})", "fmt.Println()\n\t_ = service{}"),
			[]string{"unreachable-func markers.service.Ping"}},
		{"S5 struct tag", "reflecttag",
			replace("`db:\"id\"`", ""),
			[]string{"unused-field reflecttag.row.ID"}},
		{"S6 reflection on fields", "reflecttag",
			replace("json.NewEncoder(os.Stdout).Encode(reflected{})", "_, _ = os.Stdout, reflected{}"),
			[]string{"unused-field reflecttag.reflected.Title", "unused-field reflecttag.reflected.inner",
				"unused-field reflecttag.reflected.list", "unused-type reflecttag.nested", "unused-type reflecttag.element"}},
		{"S8 linkname", "linkname",
			replaceRE(`(?m)^//go:linkname (pushed|linkedVar|pulled ).*\n`, ""),
			[]string{"unreachable-func linkname.pushed", "unused-var linkname.linkedVar",
				"unreachable-func linkname/impl.realImpl"}},
		{"S9 export", "export",
			replaceRE(`(?m)^//(export|go:wasmexport) .*\n`, ""),
			[]string{"unreachable-func export.exportedToC", "unreachable-func export.wasmAdd"}},
		{"S10 no body", "asm",
			replace("func declaredOnly() int", "func declaredOnly() int { return 0 }"),
			[]string{"unreachable-func asm.declaredOnly"}},
		{"S11 assembly reference", "asm",
			func(rel, src string) (string, bool) { return src, rel != "asm.s" },
			[]string{"unreachable-func asm.calledFromAsm", "unused-var asm.tableFromAsm"}},
		{"S12 keep directive", "keep",
			replace("//deadscan:keep", "// (directive removed)"),
			[]string{"unreachable-func keep.keptFunc", "unreachable-func keep.helperOfKept",
				"unreachable-func keep.keptSameLine", "unused-type keep.keptType", "unused-const keep.keptA",
				"unused-const keep.keptB", "unused-var keep.keptVar", "unused-field keep.partly.kept"}},
		{"S13 blank function", "blank",
			replace("func _() { blankHelper() }", ""),
			[]string{"unreachable-func blank.blankHelper"}},
		{"S14 iota group", "iota",
			replace("red color = iota", "red color = 0"),
			[]string{"unused-const iota.green"}},
		{"S15 lock marker", "markers",
			replace("func (*noCopy) Unlock() {}", ""),
			[]string{"unreachable-func markers.noCopy.Lock"}},
	}
	for _, tt := range tests {
		t.Run(tt.rule, func(t *testing.T) {
			t.Parallel()
			// The unmodified fixture must not report them...
			before := names(analyzeFixture(t, tt.fixture, fixtureConfigs[tt.fixture]))
			for _, name := range tt.appear {
				if before[name] {
					t.Fatalf("%s is reported even with the suppression in place", name)
				}
			}
			// ...and the modified copy must.
			dir := mutate(t, tt.fixture, tt.edit)
			cfg := fixtureConfigs[tt.fixture]
			cfg.Dir = dir
			fs, err := Analyze(context.Background(), cfg)
			if err != nil {
				t.Fatal(err)
			}
			expect(t, fs, tt.appear, nil)
		})
	}
}

package load

import (
	"context"
	"path/filepath"
	"testing"
)

func testdata(t *testing.T, name string) string {
	t.Helper()
	dir, err := filepath.Abs(filepath.Join("..", "..", "testdata", name))
	if err != nil {
		t.Fatal(err)
	}
	return dir
}

func localPaths(u *Unit) map[string]bool {
	m := map[string]bool{}
	for _, p := range u.Local {
		m[p.PkgPath] = true
	}
	return m
}

func TestWorkspace(t *testing.T) {
	ctx := context.Background()
	l, err := Discover(ctx, testdata(t, "workspace"))
	if err != nil {
		t.Fatal(err)
	}
	if len(l.Groups) != 1 || len(l.Groups[0].modules) != 2 {
		t.Fatalf("want one group of two modules, got %+v", l.Groups)
	}
	u, err := l.Load(ctx, l.Groups[0], Variant{}, false)
	if err != nil {
		t.Fatal(err)
	}
	got := localPaths(u)
	for _, want := range []string{"example.com/ws/app", "example.com/ws/lib"} {
		if !got[want] {
			t.Errorf("package %s not loaded as local; got %v", want, got)
		}
	}
	for _, p := range u.Pkgs {
		if p.PkgPath == "runtime" {
			if l.Classify(p) != External {
				t.Errorf("runtime classified as %v", l.Classify(p))
			}
			if len(p.Syntax) == 0 || p.TypesInfo == nil {
				t.Errorf("dependencies must be loaded with syntax and type info")
			}
		}
	}
}

func TestMultiModule(t *testing.T) {
	ctx := context.Background()
	l, err := Discover(ctx, testdata(t, "multimod"))
	if err != nil {
		t.Fatal(err)
	}
	if len(l.Groups) != 2 {
		t.Fatalf("want two groups, got %+v", l.Groups)
	}
	// The app group loads lib through its replace directive: still local.
	u, err := l.Load(ctx, l.Groups[0], Variant{}, false)
	if err != nil {
		t.Fatal(err)
	}
	got := localPaths(u)
	if !got["example.com/mm/app"] || !got["example.com/mm/lib"] {
		t.Errorf("app group: local packages = %v", got)
	}
}

func TestDiscoverInsideModule(t *testing.T) {
	// A directory with no go.mod below it, but inside a module.
	l, err := Discover(context.Background(), ".")
	if err != nil {
		t.Fatal(err)
	}
	if len(l.Groups) != 1 || l.Groups[0].modules[0].Path != "github.com/nkkumawat/deadscan" {
		t.Fatalf("got %+v", l.Groups)
	}
}

func TestDiscoverNoModule(t *testing.T) {
	if _, err := Discover(context.Background(), t.TempDir()); err == nil {
		t.Fatal("want an error for a directory without modules")
	}
}

func TestLoadError(t *testing.T) {
	ctx := context.Background()
	l, err := Discover(ctx, testdata(t, "broken"))
	if err != nil {
		t.Fatal(err)
	}
	if _, err := l.Load(ctx, l.Groups[0], Variant{}, false); err == nil {
		t.Fatal("want an error for a package that does not type-check")
	}
}

func TestMatcher(t *testing.T) {
	root := filepath.FromSlash("/r")
	tests := []struct {
		patterns []string
		path     string
		dir      string
		want     bool
	}{
		{[]string{"./..."}, "m/a", "/r/a", true},
		{[]string{"./..."}, "m", "/r", true},
		{[]string{"./..."}, "x", "/other", false},
		{[]string{"."}, "m", "/r", true},
		{[]string{"."}, "m/a", "/r/a", false},
		{[]string{"./a/..."}, "m/a/b", "/r/a/b", true},
		{[]string{"./a/..."}, "m/ab", "/r/ab", false},
		{[]string{"./a"}, "m/a/b", "/r/a/b", false},
		{[]string{"m/a/..."}, "m/a", "/r/a", true},
		{[]string{"m/a/..."}, "m/a/b", "/r/a/b", true},
		{[]string{"m/a/..."}, "m/ab", "/r/ab", false},
		{[]string{"m/.../b"}, "m/a/b", "/r/a/b", true},
		{[]string{"m/a"}, "m/a/b", "/r/a/b", false},
		{[]string{"all"}, "anything", "/x", true},
		{nil, "m", "/r", false},
	}
	for _, tt := range tests {
		got := NewMatcher(root, tt.patterns)(tt.path, filepath.FromSlash(tt.dir))
		if got != tt.want {
			t.Errorf("patterns %v, package %s in %s: got %v, want %v", tt.patterns, tt.path, tt.dir, got, tt.want)
		}
	}
}

func TestParsePlatform(t *testing.T) {
	if os, arch, err := ParsePlatform("linux/amd64"); err != nil || os != "linux" || arch != "amd64" {
		t.Errorf("got %q %q %v", os, arch, err)
	}
	for _, bad := range []string{"linux", "/amd64", "linux/", "a/b/c"} {
		if _, _, err := ParsePlatform(bad); err == nil {
			t.Errorf("%q: want error", bad)
		}
	}
}

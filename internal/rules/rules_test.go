package rules

import (
	"context"
	"go/types"
	"path/filepath"
	"strings"
	"testing"

	"github.com/nkkumawat/deadscan/internal/load"
	"github.com/nkkumawat/deadscan/internal/reach"
	"github.com/nkkumawat/deadscan/internal/refs"
)

// apply runs the rules on a single-module fixture and returns the kept and
// guarded declarations by short symbol name.
func apply(t *testing.T, name string) (keep, noUnexport map[string]string, res *Result, ix *refs.Index) {
	t.Helper()
	ctx := context.Background()
	l, err := load.Discover(ctx, filepath.Join("..", "..", "testdata", name))
	if err != nil {
		t.Fatal(err)
	}
	u, err := l.Load(ctx, l.Groups[0], load.Variant{}, false)
	if err != nil {
		t.Fatal(err)
	}
	isLocal := map[*types.Package]bool{}
	for _, p := range u.Local {
		isLocal[p.Types] = true
	}
	id := func(obj types.Object) string {
		if !isLocal[obj.Pkg()] {
			return ""
		}
		return refs.PosKey(u.Fset.Position(obj.Pos()))
	}
	ix = refs.Build(u.Fset, u.Local, id, refs.NewSymbols())
	res = Apply(Input{Fset: u.Fset, Pkgs: u.Local, Index: ix, Prog: reach.Build(u.Pkgs), ID: id})
	short := func(m map[string]string) map[string]string {
		out := map[string]string{}
		for id, reason := range m {
			if d := ix.ByID[id]; d != nil {
				out[d.Sym[strings.LastIndex(d.Sym, "/")+1:]] = reason
			}
		}
		return out
	}
	return short(res.Keep), short(res.NoUnexport), res, ix
}

func check(t *testing.T, keep map[string]string, kept, notKept []string) {
	t.Helper()
	for _, name := range kept {
		if _, ok := keep[name]; !ok {
			t.Errorf("%s should be kept", name)
		}
	}
	for _, name := range notKept {
		if reason, ok := keep[name]; ok {
			t.Errorf("%s should not be kept (%s)", name, reason)
		}
	}
}

func TestInterfaceSatisfaction(t *testing.T) {
	keep, _, _, _ := apply(t, "iface")
	check(t, keep,
		[]string{"iface.square.area", "iface.square.isShape", "iface.item.tag", "iface.base.area", "iface.base.isShape"},
		[]string{"iface.square.perimeter", "iface.circle.area", "iface.circle.isShape", "iface.item.other", "iface.base.unused"})
}

func TestConstraintSatisfaction(t *testing.T) {
	keep, _, _, _ := apply(t, "generics")
	check(t, keep,
		[]string{"generics.token.mark", "generics.entry.key"},
		[]string{"generics.token.unused", "generics.stack.pop"})
}

func TestIsKeep(t *testing.T) {
	for text, want := range map[string]bool{
		"//deadscan:keep":             true,
		"//deadscan:keep used by ops": true,
		"//deadscan:keeper":           false,
		"// deadscan:keep":            false,
		"//deadscan:kee":              false,
	} {
		if got := isKeep(text); got != want {
			t.Errorf("isKeep(%q) = %v, want %v", text, got, want)
		}
	}
}

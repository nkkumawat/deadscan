package refs

import (
	"context"
	"go/types"
	"path/filepath"
	"sort"
	"strings"
	"testing"

	"golang.org/x/tools/go/packages"

	"github.com/nkkumawat/deadscan/internal/load"
)

// build indexes a fixture, resolving every object of a local package to its
// declaration position.
func build(t *testing.T, name string) *Index {
	t.Helper()
	ctx := context.Background()
	l, err := load.Discover(ctx, filepath.Join("..", "..", "testdata", name))
	if err != nil {
		t.Fatal(err)
	}
	var local []*packages.Package
	isLocal := map[*types.Package]bool{}
	var u *load.Unit
	for _, g := range l.Groups {
		u, err = l.Load(ctx, g, load.Variant{}, false)
		if err != nil {
			t.Fatal(err)
		}
		for _, p := range u.Local {
			isLocal[p.Types] = true
		}
		local = u.Local
	}
	id := func(obj types.Object) string {
		if !isLocal[obj.Pkg()] {
			return ""
		}
		return PosKey(u.Fset.Position(obj.Pos()))
	}
	return Build(u.Fset, local, id, NewSymbols())
}

func short(sym string) string { return sym[strings.LastIndex(sym, "/")+1:] }

// edges returns "owner -> target" for every edge, by short symbol name.
func edges(ix *Index) map[string]bool {
	out := map[string]bool{}
	for from, tos := range ix.Edges {
		for to := range tos {
			if f, t := ix.ByID[from], ix.ByID[to]; f != nil && t != nil {
				out[short(f.Sym)+" -> "+short(t.Sym)] = true
			}
		}
	}
	return out
}

func set(ix *Index, ids map[string]struct{}) map[string]bool {
	out := map[string]bool{}
	for id := range ids {
		if d := ix.ByID[id]; d != nil {
			out[short(d.Sym)] = true
		}
	}
	return out
}

func TestDecls(t *testing.T) {
	ix := build(t, "basic")
	var got []string
	for _, d := range ix.Decls {
		got = append(got, short(d.Sym))
	}
	sort.Strings(got)
	want := []string{
		"basic.dead", "basic.deadCaller", "basic.live", "basic.onlyFromDead",
		"basic.onlyFromDeadType", "basic.recurse", "basic.unusedConst", "basic.unusedType",
		"basic.unusedType.method", "basic.unusedType.n", "basic.unusedVar", "basic.usedConst",
		"basic.usedType", "basic.usedType.deadMethod", "basic.usedType.n", "basic.usedVar",
	}
	if strings.Join(got, " ") != strings.Join(want, " ") {
		t.Errorf("decls:\n got %v\nwant %v", got, want)
	}
}

func TestEdgesAndRoots(t *testing.T) {
	ix := build(t, "basic")
	e := edges(ix)
	for _, want := range []string{
		"basic.deadCaller -> basic.dead",
		"basic.deadCaller -> basic.onlyFromDead",
		"basic.deadCaller -> basic.onlyFromDeadType",
		"basic.usedType.deadMethod -> basic.usedType",
	} {
		if !e[want] {
			t.Errorf("missing edge %s", want)
		}
	}
	if e["basic.recurse -> basic.recurse"] {
		t.Error("self-reference recorded as an edge")
	}
	// main is root-owned: what it references is a root reference.
	roots := set(ix, ix.Roots)
	for _, want := range []string{"basic.live", "basic.usedType", "basic.usedType.n", "basic.usedConst", "basic.usedVar"} {
		if !roots[want] {
			t.Errorf("%s should be referenced from root-owned code", want)
		}
	}
	if roots["basic.dead"] {
		t.Error("dead is not referenced from root-owned code")
	}
}

func TestFieldUses(t *testing.T) {
	ix := build(t, "fields")
	roots := set(ix, ix.Roots)
	for _, want := range []string{
		"fields.pair.first", "fields.pair.second", // unkeyed literal
		"fields.celsius.degrees", "fields.kelvin.degrees", // struct conversion
		"fields.writeOnly.n", "fields.point.x", "fields.point.y",
	} {
		if !roots[want] {
			t.Errorf("%s should be used", want)
		}
	}
	for _, not := range []string{"fields.point.z", "fields.writeOnly.never", "fields.carrier.dead"} {
		if roots[not] {
			t.Errorf("%s should not be used", not)
		}
	}
	conv := set(ix, ix.StructConv)
	if !conv["fields.celsius.degrees"] || !conv["fields.kelvin.degrees"] || len(conv) != 2 {
		t.Errorf("struct conversion fields = %v", conv)
	}
	// A field owns the references in its type; the struct does not.
	e := edges(ix)
	if !e["fields.carrier.dead -> fields.payload"] {
		t.Error("missing edge from field to its type")
	}
	if e["fields.carrier -> fields.payload"] {
		t.Error("struct should not own the references of its named fields")
	}
}

func TestEmbedded(t *testing.T) {
	ix := build(t, "embedded")
	emb := set(ix, ix.EmbeddedTypes)
	for _, want := range []string{"embedded.base", "embedded.middle", "embedded.lonely"} {
		if !emb[want] {
			t.Errorf("%s should be recorded as embedded", want)
		}
	}
	for _, d := range ix.Decls {
		if d.Kind == Field && (d.Ident.Name == "base" || d.Ident.Name == "middle" || d.Ident.Name == "lonely") {
			t.Errorf("embedded field %s must not be a reportable declaration", d.Sym)
		}
	}
	roots := set(ix, ix.Roots)
	if !roots["embedded.base.id"] || !roots["embedded.middle.depth"] || !roots["embedded.base.describe"] {
		t.Errorf("promoted selections not recorded: %v", roots)
	}
}

func TestCrossPackage(t *testing.T) {
	ix := build(t, "workspace")
	cross := set(ix, ix.Cross)
	if !cross["lib.Used"] {
		t.Error("lib.Used is referenced from the app module")
	}
	if cross["lib.Limit"] || cross["lib.helper"] {
		t.Errorf("only lib.Used is referenced across packages: %v", cross)
	}
}

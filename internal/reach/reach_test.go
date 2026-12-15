package reach

import (
	"context"
	"go/types"
	"path/filepath"
	"testing"

	"golang.org/x/tools/go/ssa"

	"github.com/nkkumawat/deadscan/internal/load"
)

func loadUnit(t *testing.T, name string) *load.Unit {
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
	return u
}

// reachableNames returns the names of the reachable functions of the local
// packages, methods as "T.m".
func reachableNames(u *load.Unit, p *Program) map[string]bool {
	var roots []*ssa.Function
	local := map[*types.Package]bool{}
	for _, pkg := range u.Local {
		local[pkg.Types] = true
		roots = append(roots, p.Entry(pkg.Types)...)
	}
	names := map[string]bool{}
	for fn := range p.Reachable(roots) {
		if !local[fn.Pkg()] {
			continue
		}
		name := fn.Name()
		if recv := fn.Signature().Recv(); recv != nil {
			T := recv.Type()
			if ptr, ok := T.(*types.Pointer); ok {
				T = ptr.Elem()
			}
			name = T.(*types.Named).Obj().Name() + "." + name
		}
		names[name] = true
	}
	return names
}

func TestReachable(t *testing.T) {
	u := loadUnit(t, "basic")
	got := reachableNames(u, Build(u.Pkgs))
	for _, name := range []string{"main", "live"} {
		if !got[name] {
			t.Errorf("%s should be reachable", name)
		}
	}
	for _, name := range []string{"dead", "deadCaller", "recurse", "usedType.deadMethod"} {
		if got[name] {
			t.Errorf("%s should not be reachable", name)
		}
	}
}

func TestInterfaceDispatch(t *testing.T) {
	u := loadUnit(t, "iface")
	p := Build(u.Pkgs)
	got := reachableNames(u, p)
	if !got["square.area"] {
		t.Error("square.area is called through an interface and should be reachable")
	}
	// RTA alone does not keep marker methods; that is the job of the
	// conversion facts.
	if got["square.isShape"] {
		t.Error("square.isShape is never called; RTA should not reach it")
	}

	var squareToShape, itemToEmpty, taggedAsserted bool
	for _, c := range p.Facts.Conversions {
		named, ok := c.Concrete.(*types.Named)
		if !ok {
			continue
		}
		switch named.Obj().Name() {
		case "square":
			for _, i := range c.Ifaces {
				if i.NumMethods() == 2 {
					squareToShape = true
				}
			}
		case "item":
			itemToEmpty = c.ToEmpty
		}
	}
	for _, i := range p.Facts.Asserted {
		if i.Iface.NumMethods() == 1 && i.Iface.Method(0).Name() == "tag" {
			taggedAsserted = true
		}
	}
	if !squareToShape {
		t.Error("missing conversion fact square -> shape")
	}
	if !itemToEmpty {
		t.Error("missing conversion fact item -> any")
	}
	if !taggedAsserted {
		t.Error("missing assertion fact for tagged")
	}
}

func TestGenericNotRootable(t *testing.T) {
	u := loadUnit(t, "generics")
	p := Build(u.Pkgs)
	for _, pkg := range u.Local {
		for _, name := range pkg.Types.Scope().Names() {
			fn, ok := pkg.Types.Scope().Lookup(name).(*types.Func)
			if !ok {
				continue
			}
			generic := fn.Signature().TypeParams().Len() > 0
			if got := p.Func(fn) == nil; got != generic {
				t.Errorf("%s: generic=%v but rootable=%v", name, generic, !got)
			}
		}
	}
	got := reachableNames(u, p)
	if !got["Map"] {
		t.Error("instantiated generic function Map should be reported reachable via its origin")
	}
	if got["Unused"] {
		t.Error("Unused is never instantiated and should not be reachable")
	}
}

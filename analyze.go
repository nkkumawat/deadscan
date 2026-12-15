package deadscan

import (
	"go/types"
	"path/filepath"
	"strings"
	"unicode"
	"unicode/utf8"

	"golang.org/x/tools/go/ssa"

	"github.com/nkkumawat/deadscan/internal/load"
	"github.com/nkkumawat/deadscan/internal/reach"
	"github.com/nkkumawat/deadscan/internal/refs"
	"github.com/nkkumawat/deadscan/internal/rules"
)

// symPrefix marks node IDs that are qualified names rather than
// positions. See DESIGN.md, "Identity across units".
const symPrefix = "sym:"

// analyzeUnit computes the declarations, references, suppressions and
// reachable functions of one loaded unit and merges them into g.
func analyzeUnit(g *graph, layout *load.Layout, unit *load.Unit, public load.Matcher, tests bool) {
	class := map[*types.Package]load.Class{}
	for _, p := range unit.Pkgs {
		if c := layout.Classify(p); c != load.External && p.Types != nil {
			class[p.Types] = c
		}
	}
	syms := refs.NewSymbols()
	cache := map[types.Object]string{}
	id := func(obj types.Object) string {
		c, ok := class[obj.Pkg()]
		if !ok {
			return ""
		}
		if s, ok := cache[obj]; ok {
			return s
		}
		s := ""
		switch c {
		case load.Local:
			if pos := unit.Fset.Position(obj.Pos()); pos.IsValid() {
				s = refs.PosKey(pos)
			}
		case load.Shadow:
			if sym := syms.Of(obj); sym != "" {
				s = symPrefix + sym
			}
		}
		cache[obj] = s
		return s
	}

	ix := refs.Build(unit.Fset, unit.Local, id, syms)
	prog := reach.Build(unit.Pkgs)
	res := rules.Apply(rules.Input{Fset: unit.Fset, Pkgs: unit.Local, Index: ix, Prog: prog, ID: id})

	// Root functions: package entry points, then every declaration that is
	// live by decree.
	var roots []*ssa.Function
	for _, p := range unit.Local {
		roots = append(roots, prog.Entry(p.Types)...)
	}
	for _, d := range ix.Decls {
		g.addDecl(d)
		root := false
		if reason, ok := res.Keep[d.ID]; ok {
			g.keep(d.ID, reason)
			if d.Kind == refs.Field {
				// A kept field is as live as its struct.
				g.edge(d.Parent, d.ID)
			} else {
				root = true
			}
		}
		if d.Exported && public(d.PkgPath, filepath.Dir(d.Pos.Filename)) {
			g.public(d.ID)
			root = true
		}
		if tests && d.TestFile && isTestFunc(d) {
			root = true
		}
		if !root {
			continue
		}
		g.root(d.ID)
		if fn, ok := d.Obj.(*types.Func); ok {
			if f := prog.Func(fn); f != nil {
				roots = append(roots, f)
			}
		}
	}
	// Suppressions of declarations this unit only sees as a shadow copy.
	for id, reason := range res.Keep {
		if strings.HasPrefix(id, symPrefix) {
			g.keep(id, reason)
			g.root(id)
		}
	}

	for fn := range prog.Reachable(roots) {
		if s := id(fn); s != "" {
			g.root(s)
		}
	}
	for from, tos := range ix.Edges {
		for to := range tos {
			g.edge(from, to)
		}
	}
	for _, e := range res.Edges {
		g.edge(e[0], e[1])
	}
	for id := range ix.Roots {
		g.root(id)
	}
	for id := range ix.Cross {
		g.cross(id)
	}
	for id := range res.NoUnexport {
		g.noUnexport(id)
	}
}

// isTestFunc reports whether d is a function the testing package runs.
func isTestFunc(d *refs.Decl) bool {
	if d.FuncDecl == nil || d.FuncDecl.Recv != nil {
		return false
	}
	for _, prefix := range []string{"Test", "Benchmark", "Fuzz", "Example"} {
		if rest, ok := strings.CutPrefix(d.Ident.Name, prefix); ok {
			r, _ := utf8.DecodeRuneInString(rest)
			return rest == "" || !unicode.IsLower(r)
		}
	}
	return false
}

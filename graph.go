package deadscan

import (
	"go/token"
	"path/filepath"
	"sort"
	"strings"

	"github.com/nkkumawat/deadscan/internal/load"
	"github.com/nkkumawat/deadscan/internal/refs"
	"github.com/nkkumawat/deadscan/report"
)

// A graph accumulates declarations and references over all units. Nodes
// are identified by strings (positions or qualified names) interned to
// integers.
type graph struct {
	ids   map[string]int32
	adj   [][]int32
	edges map[[2]int32]struct{}

	roots   map[int32]struct{}
	crossed map[int32]struct{} // referenced from another package
	inbound map[int32]struct{} // referenced by some declaration
	kept    map[int32]string   // suppressed, with the reason
	guarded map[int32]struct{} // must not be reported as over-exported
	publics map[int32]struct{} // part of the public API

	decls []*declInfo
	byID  map[int32]*declInfo
}

// declInfo is what the graph retains of a declaration once its unit has
// been discarded.
type declInfo struct {
	node     int32
	sym      int32 // node of the qualified name, or -1
	parent   int32 // node of the struct or receiver type, or -1
	kind     refs.Kind
	name     string
	pos      token.Position
	pkgPath  string
	pkgName  string
	exported bool
	initCall bool
}

func newGraph() *graph {
	return &graph{
		ids:     map[string]int32{},
		edges:   map[[2]int32]struct{}{},
		roots:   map[int32]struct{}{},
		crossed: map[int32]struct{}{},
		inbound: map[int32]struct{}{},
		kept:    map[int32]string{},
		guarded: map[int32]struct{}{},
		publics: map[int32]struct{}{},
		byID:    map[int32]*declInfo{},
	}
}

func (g *graph) node(id string) int32 {
	if n, ok := g.ids[id]; ok {
		return n
	}
	n := int32(len(g.adj))
	g.ids[id] = n
	g.adj = append(g.adj, nil)
	return n
}

func (g *graph) edge(from, to string) {
	if from == "" || to == "" || from == to {
		return
	}
	f, t := g.node(from), g.node(to)
	if _, ok := g.edges[[2]int32{f, t}]; ok {
		return
	}
	g.edges[[2]int32{f, t}] = struct{}{}
	g.adj[f] = append(g.adj[f], t)
	if !strings.HasPrefix(from, symPrefix) {
		g.inbound[t] = struct{}{}
	}
}

func (g *graph) root(id string)       { g.roots[g.node(id)] = struct{}{} }
func (g *graph) cross(id string)      { g.crossed[g.node(id)] = struct{}{} }
func (g *graph) noUnexport(id string) { g.guarded[g.node(id)] = struct{}{} }
func (g *graph) public(id string)     { g.publics[g.node(id)] = struct{}{} }

func (g *graph) keep(id, reason string) {
	n := g.node(id)
	if _, ok := g.kept[n]; !ok {
		g.kept[n] = reason
	}
}

// addDecl records a declaration. Seeing the same declaration again, in
// another unit, changes nothing.
func (g *graph) addDecl(d *refs.Decl) {
	n := g.node(d.ID)
	if _, ok := g.byID[n]; ok {
		return
	}
	info := &declInfo{
		node: n, sym: -1, parent: -1,
		kind: d.Kind, name: d.Sym, pos: d.Pos,
		pkgPath: d.PkgPath, pkgName: d.PkgName, exported: d.Exported,
		initCall: d.InitCall,
	}
	if d.Parent != "" {
		info.parent = g.node(d.Parent)
	}
	if d.Sym != "" {
		// A reference to the qualified name, made by a unit that loaded a
		// different copy of the package, is a reference to this declaration.
		info.sym = g.node(symPrefix + d.Sym)
		g.edge(symPrefix+d.Sym, d.ID)
	} else {
		info.name = d.PkgPath + "." + d.Ident.Name
	}
	g.decls = append(g.decls, info)
	g.byID[n] = info
}

// mark returns the nodes reachable from the roots.
func (g *graph) mark() []bool {
	live := make([]bool, len(g.adj))
	var work []int32
	for n := range g.roots {
		live[n] = true
		work = append(work, n)
	}
	for len(work) > 0 {
		n := work[len(work)-1]
		work = work[:len(work)-1]
		for _, m := range g.adj[n] {
			if !live[m] {
				live[m] = true
				work = append(work, m)
			}
		}
	}
	return live
}

// has reports whether set contains the declaration's node or the node of
// its qualified name.
func has[V any](set map[int32]V, d *declInfo) bool {
	if _, ok := set[d.node]; ok {
		return true
	}
	if d.sym >= 0 {
		_, ok := set[d.sym]
		return ok
	}
	return false
}

var deadKinds = map[refs.Kind]report.Kind{
	refs.Func:  report.UnreachableFunc,
	refs.Type:  report.UnusedType,
	refs.Const: report.UnusedConst,
	refs.Var:   report.UnusedVar,
	refs.Field: report.UnusedField,
}

// findings reports the dead and over-exported declarations of the packages
// accepted by target.
func (g *graph) findings(target load.Matcher) []report.Finding {
	live := g.mark()
	decls := append([]*declInfo(nil), g.decls...)
	sort.Slice(decls, func(i, j int) bool { return decls[i].node < decls[j].node })

	var out []report.Finding
	for _, d := range decls {
		if !target(d.pkgPath, filepath.Dir(d.pos.Filename)) || has(g.kept, d) || has(g.publics, d) {
			continue
		}
		f := report.Finding{Name: d.name, Pos: d.pos, Package: d.pkgPath}
		switch {
		case !live[d.node]:
			if d.kind == refs.Field && d.parent >= 0 && !live[d.parent] {
				continue // the finding for the struct type covers its fields
			}
			f.Kind = deadKinds[d.kind]
			switch {
			case d.kind == refs.Func:
				f.Reason = "unreachable from any root"
			case has(g.inbound, d):
				f.Reason = "referenced only by dead code"
			default:
				f.Reason = "never referenced"
			}
			if d.initCall {
				f.Reason += "; its initializer calls a function, check for side effects before deleting"
			}
		case d.exported && !has(g.guarded, d) && !has(g.crossed, d):
			f.Kind = report.CanUnexport
			f.Reason = "exported, but referenced only inside package " + d.pkgName
		default:
			continue
		}
		out = append(out, f)
	}
	return out
}

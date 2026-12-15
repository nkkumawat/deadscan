// Package rules decides which declarations must never be reported, and
// which exported declarations must not be reported as over-exported. Each
// rule is documented in DESIGN.md under the number given here.
package rules

import (
	"go/ast"
	"go/token"
	"go/types"
	"os"
	"regexp"
	"strings"

	"golang.org/x/tools/go/packages"

	"github.com/nkkumawat/deadscan/internal/reach"
	"github.com/nkkumawat/deadscan/internal/refs"
)

// keepDirective is the comment that suppresses findings for a declaration.
const keepDirective = "//deadscan:keep"

// Input is one loaded unit.
type Input struct {
	Fset  *token.FileSet
	Pkgs  []*packages.Package // local packages
	Index *refs.Index
	Prog  *reach.Program
	ID    refs.Resolver
}

// Result is the outcome of applying every rule to a unit.
type Result struct {
	// Keep maps the ID of each suppressed declaration to the reason. IDs
	// that are not declarations of the index may be present.
	Keep map[string]string
	// Edges are additional references implied by a rule.
	Edges [][2]string
	// NoUnexport maps the ID of each declaration that must not be reported
	// as over-exported to the reason.
	NoUnexport map[string]string
}

// Apply evaluates all rules.
func Apply(in Input) *Result {
	a := &applier{Input: in, res: &Result{Keep: map[string]string{}, NoUnexport: map[string]string{}}}
	a.syntactic()
	a.directives()
	a.assembly()
	a.interfaces()
	a.assertions()
	a.constraints()
	reflected := a.reflection()
	a.iotaGroups()
	a.lockMarkers()
	a.unexportGuards(reflected)
	return a.res
}

type applier struct {
	Input
	res *Result
}

func (a *applier) keep(id, reason string) {
	if id == "" {
		return
	}
	if _, ok := a.res.Keep[id]; !ok {
		a.res.Keep[id] = reason
	}
}

// syntactic applies the rules that need only the declaration itself:
// S1 generated files, S5 struct tags, S10 functions without a body.
func (a *applier) syntactic() {
	generated := map[*ast.File]bool{}
	for _, d := range a.Index.Decls {
		gen, ok := generated[d.File]
		if !ok {
			gen = ast.IsGenerated(d.File)
			generated[d.File] = gen
		}
		switch {
		case gen:
			a.keep(d.ID, "declared in a generated file")
		case d.Tagged:
			a.keep(d.ID, "field has a struct tag")
		case d.FuncDecl != nil && d.FuncDecl.Body == nil:
			a.keep(d.ID, "function has no body")
		}
	}
}

var (
	linknameRE = regexp.MustCompile(`^//go:linkname\s+(\S+)(?:\s+(\S+))?`)
	exportRE   = regexp.MustCompile(`^//export\s+(\S+)`)
	exportDocs = []string{"//export ", "//go:wasmexport ", "//go:cgo_export_static ", "//go:cgo_export_dynamic "}
)

// directives applies S8 (//go:linkname), S9 (//export and friends) and
// S12 (//deadscan:keep).
func (a *applier) directives() {
	bySym := map[string]string{}
	for _, d := range a.Index.Decls {
		if d.Sym != "" {
			bySym[d.Sym] = d.ID
		}
	}

	// Directives that name a declaration of their package.
	keepLines := map[*ast.File]map[int]bool{}
	for _, pkg := range a.Pkgs {
		if pkg.Types == nil {
			continue
		}
		scope := pkg.Types.Scope()
		byName := func(name, reason string) {
			if obj := scope.Lookup(name); obj != nil {
				a.keep(a.ID(obj), reason)
			}
		}
		for _, f := range pkg.Syntax {
			lines := map[int]bool{}
			keepLines[f] = lines
			for _, g := range f.Comments {
				for _, c := range g.List {
					switch {
					case isKeep(c.Text):
						lines[a.Fset.Position(c.Pos()).Line] = true
					case strings.HasPrefix(c.Text, "//go:linkname"):
						m := linknameRE.FindStringSubmatch(c.Text)
						if m == nil {
							break
						}
						byName(m[1], "referenced by //go:linkname")
						if m[2] != "" {
							// pkg.name, pkg.T.name or pkg.(*T).name
							target := strings.NewReplacer("(*", "", ")", "").Replace(m[2])
							a.keep(bySym[target], "referenced by //go:linkname")
						}
					case strings.HasPrefix(c.Text, "//export"):
						if m := exportRE.FindStringSubmatch(c.Text); m != nil {
							byName(m[1], "exported to C by //export")
						}
					}
				}
			}
		}
	}

	// Directives attached to a declaration.
	byDirective := map[string]bool{}
	for _, d := range a.Index.Decls {
		kept := keepLines[d.File][d.Pos.Line]
		for _, g := range d.Docs {
			for _, c := range g.List {
				if isKeep(c.Text) {
					kept = true
				}
				if d.FuncDecl != nil {
					for _, p := range exportDocs {
						if strings.HasPrefix(c.Text, p) {
							a.keep(d.ID, "exported by "+strings.TrimSpace(p)+" directive")
						}
					}
				}
			}
		}
		if kept {
			byDirective[d.ID] = true
			a.keep(d.ID, "marked "+keepDirective)
		}
	}
	// Keeping a type keeps its fields.
	for _, d := range a.Index.Decls {
		if d.Kind == refs.Field && byDirective[d.Parent] {
			a.keep(d.ID, "struct type is marked "+keepDirective)
		}
	}
}

func isKeep(comment string) bool {
	rest, ok := strings.CutPrefix(comment, keepDirective)
	return ok && (rest == "" || rest[0] == ' ' || rest[0] == '\t')
}

var asmSymRE = regexp.MustCompile(`·([\pL_][\pL\pN_]*)`)

// assembly applies S11: declarations referenced from the package's
// assembly files.
func (a *applier) assembly() {
	wholePkg := map[string]bool{} // package paths whose layout assembly depends on
	for _, pkg := range a.Pkgs {
		if pkg.Types == nil {
			continue
		}
		for _, name := range pkg.OtherFiles {
			if !strings.HasSuffix(strings.ToLower(name), ".s") {
				continue
			}
			src, err := os.ReadFile(name)
			if err != nil {
				// Unreadable assembly: assume it may refer to anything.
				wholePkg[pkg.PkgPath] = true
				continue
			}
			for _, m := range asmSymRE.FindAllSubmatch(src, -1) {
				if obj := pkg.Types.Scope().Lookup(string(m[1])); obj != nil {
					a.keep(a.ID(obj), "referenced from assembly")
				}
			}
			if strings.Contains(string(src), "go_asm.h") {
				wholePkg[pkg.PkgPath] = true
			}
		}
	}
	if len(wholePkg) == 0 {
		return
	}
	for _, d := range a.Index.Decls {
		if wholePkg[d.PkgPath] && (d.Kind == refs.Const || d.Kind == refs.Field) {
			a.keep(d.ID, "package has assembly that includes go_asm.h")
		}
	}
}

// interfaces applies S2: methods a type needs in order to satisfy the
// interfaces it is converted or asserted to.
func (a *applier) interfaces() {
	const reason = "needed to satisfy an interface the type is used as"
	for _, c := range a.Prog.Facts.Conversions {
		if !a.mayHaveLocalMethods(c.Concrete, 0) {
			continue
		}
		mset := a.Prog.MethodSet(c.Concrete)
		if mset.Len() == 0 {
			continue
		}
		for _, iface := range c.Ifaces {
			a.keepMethods(mset, iface, reason)
		}
		for _, as := range a.Prog.Facts.Asserted {
			if !hasAll(mset, as.Iface) {
				continue
			}
			// Where type parameters are involved, the instantiations that
			// will meet at run time are unknown: matching names suffice.
			if c.Generic || as.Generic || types.Implements(c.Concrete, as.Iface) {
				a.keepMethods(mset, as.Iface, reason)
			}
		}
	}
}

// assertions completes S2 for compile-time assertions, var _ I = T{}. SSA
// evaluates the right-hand side but, the variable being blank, emits no
// conversion to I.
func (a *applier) assertions() {
	const reason = "needed by a compile-time interface assertion"
	for _, pkg := range a.Pkgs {
		info := pkg.TypesInfo
		if info == nil {
			continue
		}
		for _, f := range pkg.Syntax {
			ast.Inspect(f, func(n ast.Node) bool {
				vs, ok := n.(*ast.ValueSpec)
				if !ok || vs.Type == nil || len(vs.Values) != len(vs.Names) {
					return true
				}
				t := info.TypeOf(vs.Type)
				if t == nil {
					return true
				}
				iface, ok := t.Underlying().(*types.Interface)
				if !ok || iface.NumMethods() == 0 {
					return true
				}
				for i, name := range vs.Names {
					if name.Name != "_" {
						continue
					}
					if vt := info.TypeOf(vs.Values[i]); vt != nil {
						a.keepMethods(a.Prog.MethodSet(vt), iface, reason)
					}
				}
				return true
			})
		}
	}
}

// mayHaveLocalMethods reports whether the method set of t can contain a
// method declared in a package under analysis.
func (a *applier) mayHaveLocalMethods(t types.Type, depth int) bool {
	if depth > 8 {
		return true
	}
	t = types.Unalias(t)
	if p, ok := t.(*types.Pointer); ok {
		t = types.Unalias(p.Elem())
	}
	switch t := t.(type) {
	case *types.Named:
		return a.ID(t.Origin().Obj()) != ""
	case *types.Struct:
		for f := range t.Fields() {
			if f.Embedded() && a.mayHaveLocalMethods(f.Type(), depth+1) {
				return true
			}
		}
	}
	return false
}

func hasAll(mset *types.MethodSet, iface *types.Interface) bool {
	for m := range iface.Methods() {
		if mset.Lookup(m.Pkg(), m.Name()) == nil {
			return false
		}
	}
	return true
}

func (a *applier) keepMethods(mset *types.MethodSet, iface *types.Interface, reason string) {
	for m := range iface.Methods() {
		sel := mset.Lookup(m.Pkg(), m.Name())
		if sel == nil {
			continue
		}
		if fn, ok := sel.Obj().(*types.Func); ok {
			a.keep(a.ID(fn.Origin()), reason)
		}
	}
}

// constraints applies S3: methods a type argument needs in order to
// satisfy the constraint of its type parameter.
func (a *applier) constraints() {
	const reason = "needed to satisfy a type constraint"
	for _, pkg := range a.Pkgs {
		if pkg.TypesInfo == nil {
			continue
		}
		for ident, inst := range pkg.TypesInfo.Instances {
			var tparams *types.TypeParamList
			switch obj := pkg.TypesInfo.Uses[ident].(type) {
			case *types.Func:
				tparams = obj.Signature().TypeParams()
			case *types.TypeName:
				switch t := obj.Type().(type) {
				case *types.Named:
					tparams = t.TypeParams()
				case *types.Alias:
					tparams = t.TypeParams()
				}
			}
			if tparams == nil {
				continue
			}
			for i := 0; i < inst.TypeArgs.Len() && i < tparams.Len(); i++ {
				iface, ok := tparams.At(i).Constraint().Underlying().(*types.Interface)
				if !ok || iface.NumMethods() == 0 {
					continue
				}
				a.keepMethods(a.Prog.MethodSet(inst.TypeArgs.At(i)), iface, reason)
			}
		}
	}
}

// reflection applies S6. A value converted to an interface may be handed
// to a reflection-based API (encoding/json, encoding/gob, fmt, text/template,
// database/sql, ...), which reads the fields of every struct reachable
// through its type. For a conversion to the empty interface, the usual
// parameter type of such APIs, every field is kept. For a conversion to any
// other interface, exported fields are kept: those are what an encoder in
// another package can see. It returns the IDs of the named types visited.
func (a *applier) reflection() map[string]bool {
	named := map[string]bool{}
	walker := func(exportedOnly bool, reason string) func(types.Type) {
		seen := map[types.Type]bool{}
		var walk func(t types.Type, depth int)
		walk = func(t types.Type, depth int) {
			t = types.Unalias(t)
			if depth > 64 || seen[t] {
				return
			}
			seen[t] = true
			switch t := t.(type) {
			case *types.Named:
				if id := a.ID(t.Origin().Obj()); id != "" {
					named[id] = true
				}
				walk(t.Underlying(), depth+1)
			case *types.Pointer:
				walk(t.Elem(), depth+1)
			case *types.Slice:
				walk(t.Elem(), depth+1)
			case *types.Array:
				walk(t.Elem(), depth+1)
			case *types.Chan:
				walk(t.Elem(), depth+1)
			case *types.Map:
				walk(t.Key(), depth+1)
				walk(t.Elem(), depth+1)
			case *types.Struct:
				for f := range t.Fields() {
					if exportedOnly && !f.Exported() && !f.Embedded() {
						continue
					}
					a.keep(a.ID(f.Origin()), reason)
					walk(f.Type(), depth+1)
				}
			}
		}
		return func(t types.Type) { walk(t, 0) }
	}
	all := walker(false, "struct may be read by reflection (converted to an empty interface)")
	exported := walker(true, "exported field may be read by reflection (struct is used as an interface value)")
	for _, c := range a.Prog.Facts.Conversions {
		if c.ToEmpty {
			all(c.Concrete)
		}
	}
	for _, c := range a.Prog.Facts.Conversions {
		if len(c.Ifaces) > 0 {
			exported(c.Concrete)
		}
	}
	return named
}

// iotaGroups applies S14: the constants of a parenthesised block that uses
// iota live or die together.
func (a *applier) iotaGroups() {
	groups := map[*ast.GenDecl][]*refs.Decl{}
	var order []*ast.GenDecl
	for _, d := range a.Index.Decls {
		if d.Kind != refs.Const || !d.Gen.Lparen.IsValid() {
			continue
		}
		if groups[d.Gen] == nil {
			order = append(order, d.Gen)
		}
		groups[d.Gen] = append(groups[d.Gen], d)
	}
	iota := types.Universe.Lookup("iota")
	for _, gd := range order {
		members := groups[gd]
		if len(members) < 2 {
			continue
		}
		info := members[0].Pkg.TypesInfo
		uses := false
		ast.Inspect(gd, func(n ast.Node) bool {
			if id, ok := n.(*ast.Ident); ok && info.Uses[id] == iota {
				uses = true
			}
			return !uses
		})
		if !uses {
			continue
		}
		for i, d := range members {
			next := members[(i+1)%len(members)]
			a.res.Edges = append(a.res.Edges, [2]string{d.ID, next.ID})
		}
	}
}

// lockMarkers applies S15: an empty Lock/Unlock pair exists to be found by
// go vet's copylocks check, not to be called.
func (a *applier) lockMarkers() {
	type pair struct{ lock, unlock *refs.Decl }
	pairs := map[string]*pair{}
	for _, d := range a.Index.Decls {
		fd := d.FuncDecl
		if fd == nil || d.Parent == "" || fd.Body == nil || len(fd.Body.List) != 0 ||
			fd.Type.Params.NumFields() != 0 || fd.Type.Results.NumFields() != 0 {
			continue
		}
		p := pairs[d.Parent]
		if p == nil {
			p = &pair{}
			pairs[d.Parent] = p
		}
		switch d.Ident.Name {
		case "Lock":
			p.lock = d
		case "Unlock":
			p.unlock = d
		}
	}
	for _, p := range pairs {
		if p.lock != nil && p.unlock != nil {
			a.keep(p.lock.ID, "Lock/Unlock marker for go vet")
			a.keep(p.unlock.ID, "Lock/Unlock marker for go vet")
		}
	}
}

// unexportGuards records the exported declarations whose name may matter
// even though no other package refers to it.
func (a *applier) unexportGuards(reflected map[string]bool) {
	converted := map[string]bool{}
	for _, c := range a.Prog.Facts.Conversions {
		t := types.Unalias(c.Concrete)
		if p, ok := t.(*types.Pointer); ok {
			t = types.Unalias(p.Elem())
		}
		if named, ok := t.(*types.Named); ok {
			if id := a.ID(named.Origin().Obj()); id != "" {
				converted[id] = true
			}
		}
	}
	for _, d := range a.Index.Decls {
		if !d.Exported {
			continue
		}
		reason := ""
		switch {
		case d.PkgName == "main":
			reason = "package main cannot be imported"
		case d.TestFile:
			reason = "declared in a test file"
		case d.Kind == refs.Func && d.Parent != "":
			_, embedded := a.Index.EmbeddedTypes[d.Parent]
			_, typeArg := a.Index.TypeArgs[d.Parent]
			switch {
			case converted[d.Parent]:
				reason = "receiver type is converted to an interface"
			case reflected[d.Parent]:
				reason = "receiver type is visible to reflection"
			case embedded:
				reason = "receiver type is embedded in a struct"
			case typeArg:
				reason = "receiver type is used as a type argument"
			}
		case d.Kind == refs.Field:
			if _, ok := a.Index.StructConv[d.ID]; ok {
				reason = "struct is converted to another struct type"
			}
		}
		if reason != "" {
			a.res.NoUnexport[d.ID] = reason
		}
	}
}

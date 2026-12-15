// Package refs indexes the declarations of a set of packages and the
// references between them, using types.Info.Uses and Selections. It applies
// no policy: deciding what is live or suppressed is left to the caller.
package refs

import (
	"fmt"
	"go/ast"
	"go/token"
	"go/types"
	"strings"

	"golang.org/x/tools/go/packages"
)

// Kind classifies a declaration.
type Kind int

const (
	Func  Kind = iota // function or method
	Type              // package-level type
	Const             // package-level constant
	Var               // package-level variable
	Field             // named field of a package-level struct type
)

// root is the owner of references made by code that always runs or is
// never reported: initializers, init, main, and blank declarations.
const root = "\x00root"

// A Resolver maps an object to the ID of its graph node, or "" if the
// object is of no interest (it belongs to a dependency, say).
type Resolver func(types.Object) string

// PosKey is the node ID of a declaration at the given position.
func PosKey(p token.Position) string {
	return fmt.Sprintf("%s:%d:%d", p.Filename, p.Line, p.Column)
}

// A Decl is a declaration that could be reported.
type Decl struct {
	ID       string // node ID
	Sym      string // qualified name: pkg.Name, pkg.T.Method, pkg.T.field
	Kind     Kind
	Pos      token.Position
	PkgPath  string
	PkgName  string
	Exported bool
	TestFile bool   // declared in a _test.go file
	Parent   string // field: ID of its struct type; method: ID of its receiver type
	Tagged   bool   // field with a struct tag
	InitCall bool   // variable whose initializer calls a function

	Obj      types.Object
	Pkg      *packages.Package
	File     *ast.File
	Ident    *ast.Ident
	Docs     []*ast.CommentGroup // doc and line comments that apply to the declaration
	FuncDecl *ast.FuncDecl       // Func only
	Gen      *ast.GenDecl        // all other kinds
}

// An Index holds the declarations of one loaded unit and the references
// found in their syntax.
type Index struct {
	Decls []*Decl
	ByID  map[string]*Decl

	Edges map[string]map[string]struct{} // owner ID -> referenced IDs
	Roots map[string]struct{}            // IDs referenced by code that always runs
	Cross map[string]struct{}            // IDs referenced from another package

	EmbeddedTypes map[string]struct{} // types embedded in some struct
	TypeArgs      map[string]struct{} // types used as (part of) a type argument
	StructConv    map[string]struct{} // fields of structs in struct-to-struct conversions
}

// Build indexes pkgs. Files shared by several packages (a package and its
// test variant) are indexed once.
func Build(fset *token.FileSet, pkgs []*packages.Package, id Resolver, syms *Symbols) *Index {
	ix := &Index{
		ByID:          map[string]*Decl{},
		Edges:         map[string]map[string]struct{}{},
		Roots:         map[string]struct{}{},
		Cross:         map[string]struct{}{},
		EmbeddedTypes: map[string]struct{}{},
		TypeArgs:      map[string]struct{}{},
		StructConv:    map[string]struct{}{},
	}
	seen := map[string]bool{}
	for _, pkg := range pkgs {
		if pkg.TypesInfo == nil || pkg.Types == nil {
			continue
		}
		b := &builder{fset: fset, id: id, syms: syms, ix: ix, pkg: pkg, info: pkg.TypesInfo}
		for _, f := range pkg.Syntax {
			name := fset.File(f.Pos()).Name()
			if seen[name] {
				continue
			}
			seen[name] = true
			b.file(f, strings.HasSuffix(name, "_test.go"))
		}
		for _, inst := range pkg.TypesInfo.Instances {
			for targ := range inst.TypeArgs.Types() {
				b.namedIn(targ, func(tn *types.TypeName) {
					if tid := id(tn); tid != "" {
						ix.TypeArgs[tid] = struct{}{}
					}
				})
			}
		}
	}
	return ix
}

type builder struct {
	fset *token.FileSet
	id   Resolver
	syms *Symbols
	ix   *Index
	pkg  *packages.Package
	info *types.Info
	cur  *ast.File // file being indexed
	test bool      // cur is a _test.go file
}

func (b *builder) file(f *ast.File, test bool) {
	b.cur, b.test = f, test
	for _, d := range f.Decls {
		switch d := d.(type) {
		case *ast.FuncDecl:
			b.funcDecl(d)
		case *ast.GenDecl:
			switch d.Tok {
			case token.TYPE:
				for _, s := range d.Specs {
					b.typeSpec(d, s.(*ast.TypeSpec))
				}
			case token.CONST, token.VAR:
				for _, s := range d.Specs {
					b.valueSpec(d, s.(*ast.ValueSpec))
				}
			}
		}
	}
}

// decl registers a declaration, or returns nil if the identifier does not
// declare a reportable object.
func (b *builder) decl(kind Kind, ident *ast.Ident, docs ...*ast.CommentGroup) *Decl {
	if ident.Name == "_" {
		return nil
	}
	obj := b.info.Defs[ident]
	if obj == nil {
		return nil
	}
	id := b.id(obj)
	if id == "" {
		return nil
	}
	if d := b.ix.ByID[id]; d != nil {
		return d
	}
	d := &Decl{
		ID:       id,
		Sym:      b.syms.Of(obj),
		Kind:     kind,
		Pos:      b.fset.Position(ident.Pos()),
		PkgPath:  b.pkg.PkgPath,
		PkgName:  b.pkg.Name,
		Exported: ident.IsExported(),
		TestFile: b.test,
		Obj:      obj,
		Pkg:      b.pkg,
		File:     b.cur,
		Ident:    ident,
	}
	for _, g := range docs {
		if g != nil {
			d.Docs = append(d.Docs, g)
		}
	}
	b.ix.Decls = append(b.ix.Decls, d)
	b.ix.ByID[id] = d
	return d
}

func (b *builder) funcDecl(fd *ast.FuncDecl) {
	name := fd.Name.Name
	if fd.Recv == nil && (name == "init" || name == "main" && b.pkg.Name == "main") {
		b.walk(fd, []string{root})
		return
	}
	d := b.decl(Func, fd.Name, fd.Doc)
	if d == nil {
		b.walk(fd, []string{root})
		return
	}
	d.FuncDecl = fd
	if fn, ok := d.Obj.(*types.Func); ok {
		if tn := recvTypeName(fn); tn != nil {
			d.Parent = b.id(tn)
		}
	}
	b.walk(fd, []string{d.ID})
}

func (b *builder) typeSpec(gd *ast.GenDecl, ts *ast.TypeSpec) {
	owners := []string{root}
	d := b.decl(Type, ts.Name, gd.Doc, ts.Doc, ts.Comment)
	if d != nil {
		d.Gen = gd
		owners = []string{d.ID}
	}
	if ts.TypeParams != nil {
		b.walk(ts.TypeParams, owners)
	}
	st, ok := ast.Unparen(ts.Type).(*ast.StructType)
	if !ok || ts.Assign.IsValid() || d == nil {
		b.walk(ts.Type, owners)
		return
	}
	b.noteEmbedded(st)
	for _, f := range st.Fields.List {
		fieldOwners := owners
		var named []string
		for _, name := range f.Names {
			fd := b.decl(Field, name, f.Doc, f.Comment)
			if fd == nil {
				continue
			}
			fd.Gen = gd
			fd.Parent = d.ID
			fd.Tagged = f.Tag != nil
			named = append(named, fd.ID)
		}
		if len(named) > 0 {
			fieldOwners = named
		}
		b.walk(f.Type, fieldOwners)
	}
}

func (b *builder) valueSpec(gd *ast.GenDecl, vs *ast.ValueSpec) {
	kind := Var
	if gd.Tok == token.CONST {
		kind = Const
	}
	initCall := kind == Var && b.calls(vs.Values)
	var owners []string
	for _, name := range vs.Names {
		if d := b.decl(kind, name, gd.Doc, vs.Doc, vs.Comment); d != nil {
			d.Gen = gd
			d.InitCall = initCall
			owners = append(owners, d.ID)
		}
	}
	if len(owners) == 0 {
		owners = []string{root}
	}
	if vs.Type != nil {
		b.walk(vs.Type, owners)
	}
	// Variable initializers run whether or not the variable is read.
	if kind == Var {
		owners = []string{root}
	}
	for _, v := range vs.Values {
		b.walk(v, owners)
	}
}

// calls reports whether any expression calls a function. Conversions and
// builtins do not count.
func (b *builder) calls(exprs []ast.Expr) bool {
	found := false
	for _, e := range exprs {
		ast.Inspect(e, func(n ast.Node) bool {
			if call, ok := n.(*ast.CallExpr); ok {
				if tv := b.info.Types[call.Fun]; !tv.IsType() && !tv.IsBuiltin() {
					found = true
				}
			}
			return !found
		})
	}
	return found
}

// walk records every reference inside n as made by owners.
func (b *builder) walk(n ast.Node, owners []string) {
	ast.Inspect(n, func(n ast.Node) bool {
		switch n := n.(type) {
		case *ast.Ident:
			if obj := b.info.Uses[n]; obj != nil {
				b.use(owners, obj)
			}
		case *ast.SelectorExpr:
			// A selection through embedded fields uses each of them.
			if sel := b.info.Selections[n]; sel != nil && len(sel.Index()) > 1 {
				t := sel.Recv()
				for _, i := range sel.Index()[:len(sel.Index())-1] {
					st := structOf(t)
					if st == nil || i >= st.NumFields() {
						break
					}
					f := st.Field(i)
					b.use(owners, f)
					t = f.Type()
				}
			}
		case *ast.CompositeLit:
			// An unkeyed struct literal sets every field by position.
			if len(n.Elts) > 0 {
				if _, keyed := n.Elts[0].(*ast.KeyValueExpr); !keyed {
					if st := structOf(b.info.TypeOf(n)); st != nil {
						b.useFields(owners, st, false)
					}
				}
			}
		case *ast.CallExpr:
			// A conversion between struct types relies on every field of both.
			if len(n.Args) == 1 {
				if tv, ok := b.info.Types[n.Fun]; ok && tv.IsType() {
					to, from := tv.Type, b.info.TypeOf(n.Args[0])
					if from != nil && !types.Identical(to, from) {
						if s1, s2 := structOf(to), structOf(from); s1 != nil && s2 != nil {
							b.useFields(owners, s1, true)
							b.useFields(owners, s2, true)
						}
					}
				}
			}
		case *ast.StructType:
			b.noteEmbedded(n)
		}
		return true
	})
}

func (b *builder) useFields(owners []string, st *types.Struct, conv bool) {
	for f := range st.Fields() {
		b.use(owners, f)
		if conv {
			if fid := b.id(f.Origin()); fid != "" {
				b.ix.StructConv[fid] = struct{}{}
			}
		}
	}
}

// noteEmbedded records the types embedded in st.
func (b *builder) noteEmbedded(st *ast.StructType) {
	for _, f := range st.Fields.List {
		if len(f.Names) > 0 {
			continue
		}
		if tn := typeName(b.info.TypeOf(f.Type)); tn != nil {
			if tid := b.id(tn); tid != "" {
				b.ix.EmbeddedTypes[tid] = struct{}{}
			}
		}
	}
}

// use records a reference to obj from each owner.
func (b *builder) use(owners []string, obj types.Object) {
	switch o := obj.(type) {
	case *types.Func:
		obj = o.Origin()
	case *types.Var:
		if !o.IsField() && (o.Pkg() == nil || o.Parent() != o.Pkg().Scope()) {
			return // local variable or parameter
		}
		obj = o.Origin()
	case *types.TypeName, *types.Const:
		if o.Pkg() == nil || o.Parent() != o.Pkg().Scope() {
			return // predeclared, local, or a type parameter
		}
	default:
		return
	}
	tid := b.id(obj)
	if tid == "" {
		return
	}
	for _, owner := range owners {
		switch owner {
		case root:
			b.ix.Roots[tid] = struct{}{}
		case tid:
			// self-reference
		default:
			m := b.ix.Edges[owner]
			if m == nil {
				m = map[string]struct{}{}
				b.ix.Edges[owner] = m
			}
			m[tid] = struct{}{}
		}
	}
	if obj.Pkg().Path() != b.pkg.PkgPath {
		b.ix.Cross[tid] = struct{}{}
		// Using a function, variable or field from another package also
		// uses, implicitly, the named types its type is made of.
		if _, isType := obj.(*types.TypeName); !isType {
			b.namedIn(obj.Type(), func(tn *types.TypeName) {
				if tn.Pkg() == nil || tn.Pkg().Path() == b.pkg.PkgPath {
					return
				}
				if id := b.id(tn); id != "" {
					b.ix.Cross[id] = struct{}{}
				}
			})
		}
	}
}

// namedIn calls fn for each named type that t is composed of, without
// looking inside the definition of those named types.
func (b *builder) namedIn(t types.Type, fn func(*types.TypeName)) {
	if t == nil {
		return
	}
	switch t := t.(type) {
	case *types.Alias:
		fn(t.Obj())
		b.namedIn(types.Unalias(t), fn)
	case *types.Named:
		fn(t.Origin().Obj())
		for targ := range t.TypeArgs().Types() {
			b.namedIn(targ, fn)
		}
	case *types.Pointer:
		b.namedIn(t.Elem(), fn)
	case *types.Slice:
		b.namedIn(t.Elem(), fn)
	case *types.Array:
		b.namedIn(t.Elem(), fn)
	case *types.Chan:
		b.namedIn(t.Elem(), fn)
	case *types.Map:
		b.namedIn(t.Key(), fn)
		b.namedIn(t.Elem(), fn)
	case *types.Struct:
		for f := range t.Fields() {
			b.namedIn(f.Type(), fn)
		}
	case *types.Tuple:
		for v := range t.Variables() {
			b.namedIn(v.Type(), fn)
		}
	case *types.Signature:
		b.namedIn(t.Params(), fn)
		b.namedIn(t.Results(), fn)
	}
}

// structOf returns the struct type underlying t or *t, or nil.
func structOf(t types.Type) *types.Struct {
	if t == nil {
		return nil
	}
	if p, ok := t.Underlying().(*types.Pointer); ok {
		t = p.Elem()
	}
	st, _ := t.Underlying().(*types.Struct)
	return st
}

// typeName returns the declared name of t or *t, or nil if it has none.
func typeName(t types.Type) *types.TypeName {
	if t == nil {
		return nil
	}
	if p, ok := types.Unalias(t).(*types.Pointer); ok {
		t = p.Elem()
	}
	switch t := t.(type) {
	case *types.Alias:
		return t.Obj()
	case *types.Named:
		return t.Origin().Obj()
	}
	return nil
}

// recvTypeName returns the name of the receiver's base type, or nil if fn
// is not a method of a named type.
func recvTypeName(fn *types.Func) *types.TypeName {
	recv := fn.Signature().Recv()
	if recv == nil {
		return nil
	}
	t := types.Unalias(recv.Type())
	if p, ok := t.(*types.Pointer); ok {
		t = types.Unalias(p.Elem())
	}
	if named, ok := t.(*types.Named); ok {
		return named.Origin().Obj()
	}
	return nil
}

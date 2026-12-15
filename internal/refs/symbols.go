package refs

import "go/types"

// Symbols computes position-independent qualified names for objects:
// "pkg.Name" for package-level objects, "pkg.T.Method" for methods and
// "pkg.T.field" for fields of package-level struct types. They identify a
// declaration across different copies of the same package.
type Symbols struct {
	fields map[*types.Package]map[*types.Var]string
}

// NewSymbols returns an empty symbol cache.
func NewSymbols() *Symbols {
	return &Symbols{fields: map[*types.Package]map[*types.Var]string{}}
}

// Of returns the qualified name of obj, or "" if it has none.
func (s *Symbols) Of(obj types.Object) string {
	pkg := obj.Pkg()
	if pkg == nil {
		return ""
	}
	switch o := obj.(type) {
	case *types.Func:
		o = o.Origin()
		if o.Signature().Recv() != nil {
			if tn := recvTypeName(o); tn != nil {
				return pkg.Path() + "." + tn.Name() + "." + o.Name()
			}
			return ""
		}
	case *types.Var:
		if o.IsField() {
			return s.fieldsOf(pkg)[o.Origin()]
		}
	}
	if obj.Parent() != pkg.Scope() {
		return ""
	}
	return pkg.Path() + "." + obj.Name()
}

// fieldsOf names the direct fields of every package-level struct type.
func (s *Symbols) fieldsOf(pkg *types.Package) map[*types.Var]string {
	if m, ok := s.fields[pkg]; ok {
		return m
	}
	m := map[*types.Var]string{}
	scope := pkg.Scope()
	for _, name := range scope.Names() {
		tn, ok := scope.Lookup(name).(*types.TypeName)
		if !ok || tn.IsAlias() {
			continue
		}
		st, ok := tn.Type().Underlying().(*types.Struct)
		if !ok {
			continue
		}
		for f := range st.Fields() {
			m[f] = pkg.Path() + "." + name + "." + f.Name()
		}
	}
	s.fields[pkg] = m
	return m
}

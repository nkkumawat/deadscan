// Package reach builds the SSA form of a loaded program, collects the
// conversions to interface types that occur anywhere in it, and computes
// function reachability with Rapid Type Analysis.
package reach

import (
	"go/types"

	"golang.org/x/tools/go/callgraph/rta"
	"golang.org/x/tools/go/packages"
	"golang.org/x/tools/go/ssa"
	"golang.org/x/tools/go/ssa/ssautil"
	"golang.org/x/tools/go/types/typeutil"
)

// A Program is the SSA form of one loaded unit.
type Program struct {
	prog  *ssa.Program
	Facts *Facts
}

// A Conversion records that values of a concrete type are converted to
// interface types somewhere in the program.
type Conversion struct {
	Concrete types.Type
	Ifaces   []*types.Interface // distinct non-empty target interfaces
	ToEmpty  bool               // converted to an interface with no methods
	// Generic is set if Concrete is written in terms of type parameters:
	// the conversion occurs in the body of a generic function, and stands
	// for every instantiation of it.
	Generic bool
}

// An Assertion is the interface type targeted by a type assertion or a
// case of a type switch.
type Assertion struct {
	Iface   *types.Interface
	Generic bool // written in terms of type parameters
}

// Facts are properties of the whole program that do not depend on
// reachability: unreachable code must compile too.
type Facts struct {
	Conversions []*Conversion // one per distinct concrete type
	Asserted    []Assertion   // distinct targets of type assertions and switches
}

// Build constructs SSA for pkgs and all their dependencies, which must have
// been loaded with syntax and type information, and scans every function for
// facts.
func Build(pkgs []*packages.Package) *Program {
	prog, _ := ssautil.AllPackages(pkgs, ssa.InstantiateGenerics)
	prog.Build()
	p := &Program{prog: prog}
	p.Facts = p.scan()
	return p
}

// MethodSet returns the method set of T.
func (p *Program) MethodSet(T types.Type) *types.MethodSet {
	return p.prog.MethodSets.MethodSet(T)
}

// Func returns the SSA function for a declared function or method that can
// serve as an analysis root, or nil. Generic functions and methods of
// generic types have no single body that RTA can analyse soundly.
func (p *Program) Func(obj *types.Func) *ssa.Function {
	fn := p.prog.FuncValue(obj)
	if fn == nil || isGeneric(fn) {
		return nil
	}
	return fn
}

// Entry returns the entry points of a package: its initializer, and main if
// it is a main package.
func (p *Program) Entry(pkg *types.Package) []*ssa.Function {
	sp := p.prog.Package(pkg)
	if sp == nil {
		return nil
	}
	var fns []*ssa.Function
	if init := sp.Func("init"); init != nil {
		fns = append(fns, init)
	}
	if pkg.Name() == "main" {
		if main := sp.Func("main"); main != nil {
			fns = append(fns, main)
		}
	}
	return fns
}

// Reachable runs RTA from roots and returns the declared functions and
// methods it reaches. Instantiations are reported as their generic origin.
func (p *Program) Reachable(roots []*ssa.Function) map[*types.Func]bool {
	out := make(map[*types.Func]bool)
	res := rta.Analyze(roots, false)
	if res == nil {
		return out
	}
	for fn := range res.Reachable {
		if obj := source(fn); obj != nil {
			out[obj] = true
		}
	}
	return out
}

// source returns the declared function that fn was built from, or nil for
// anonymous functions and synthetic wrappers.
func source(fn *ssa.Function) *types.Func {
	if o := fn.Origin(); o != nil {
		fn = o
	} else if fn.Synthetic != "" {
		return nil
	}
	obj, _ := fn.Object().(*types.Func)
	if obj == nil {
		return nil
	}
	return obj.Origin()
}

func isGeneric(fn *ssa.Function) bool {
	return fn.TypeParams().Len() > 0 && len(fn.TypeArgs()) == 0
}

// scan visits every function of the program: package members, declared
// methods, and anything they refer to (closures, instantiations, wrappers).
func (p *Program) scan() *Facts {
	var (
		convs    typeutil.Map // concrete type -> *convEntry
		asserted typeutil.Map // interface type -> *types.Interface
		facts    = &Facts{}
		seen     = make(map[*ssa.Function]bool)
		work     []*ssa.Function
	)
	type convEntry struct {
		c      *Conversion
		ifaces typeutil.Map
	}
	add := func(fn *ssa.Function) {
		if fn != nil && !seen[fn] {
			seen[fn] = true
			work = append(work, fn)
		}
	}
	for _, pkg := range p.prog.AllPackages() {
		for _, m := range pkg.Members {
			switch m := m.(type) {
			case *ssa.Function:
				add(m)
			case *ssa.Type:
				if named, ok := types.Unalias(m.Type()).(*types.Named); ok {
					for method := range named.Methods() {
						add(p.prog.FuncValue(method))
					}
				}
			}
		}
	}

	var space [16]*ssa.Value
	for len(work) > 0 {
		fn := work[len(work)-1]
		work = work[:len(work)-1]
		for _, anon := range fn.AnonFuncs {
			add(anon)
		}
		for _, b := range fn.Blocks {
			for _, instr := range b.Instrs {
				switch instr := instr.(type) {
				case *ssa.MakeInterface:
					T := instr.X.Type()
					iface, ok := instr.Type().Underlying().(*types.Interface)
					if !ok {
						break
					}
					if _, bare := types.Unalias(T).(*types.TypeParam); bare {
						break // nothing is known about the concrete type
					}
					e, _ := convs.At(T).(*convEntry)
					if e == nil {
						e = &convEntry{c: &Conversion{Concrete: T, Generic: mentionsTypeParam(T)}}
						convs.Set(T, e)
						facts.Conversions = append(facts.Conversions, e.c)
					}
					if iface.NumMethods() == 0 {
						e.c.ToEmpty = true
					} else if e.ifaces.At(iface) == nil {
						e.ifaces.Set(iface, true)
						e.c.Ifaces = append(e.c.Ifaces, iface)
					}
				case *ssa.TypeAssert:
					iface, ok := instr.AssertedType.Underlying().(*types.Interface)
					if !ok || iface.NumMethods() == 0 {
						break
					}
					if asserted.At(iface) == nil {
						asserted.Set(iface, true)
						facts.Asserted = append(facts.Asserted, Assertion{iface, mentionsIfaceTypeParam(iface)})
					}
				}
				for _, op := range instr.Operands(space[:0]) {
					if g, ok := (*op).(*ssa.Function); ok {
						add(g)
					}
				}
			}
		}
	}
	return facts
}

// mentionsIfaceTypeParam reports whether a method signature of iface is
// written in terms of a type parameter.
func mentionsIfaceTypeParam(iface *types.Interface) bool {
	for m := range iface.Methods() {
		if mentionsTypeParam(m.Type()) {
			return true
		}
	}
	return false
}

// mentionsTypeParam reports whether t is written in terms of a type
// parameter. It does not look inside the underlying type of named types,
// so it terminates on recursive types.
func mentionsTypeParam(t types.Type) bool {
	switch t := types.Unalias(t).(type) {
	case *types.TypeParam:
		return true
	case *types.Named:
		for targ := range t.TypeArgs().Types() {
			if mentionsTypeParam(targ) {
				return true
			}
		}
	case *types.Pointer:
		return mentionsTypeParam(t.Elem())
	case *types.Slice:
		return mentionsTypeParam(t.Elem())
	case *types.Array:
		return mentionsTypeParam(t.Elem())
	case *types.Chan:
		return mentionsTypeParam(t.Elem())
	case *types.Map:
		return mentionsTypeParam(t.Key()) || mentionsTypeParam(t.Elem())
	case *types.Struct:
		for f := range t.Fields() {
			if mentionsTypeParam(f.Type()) {
				return true
			}
		}
	case *types.Tuple:
		for v := range t.Variables() {
			if mentionsTypeParam(v.Type()) {
				return true
			}
		}
	case *types.Signature:
		return mentionsTypeParam(t.Params()) || mentionsTypeParam(t.Results())
	}
	return false
}

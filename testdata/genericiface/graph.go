// Fixture: a generic library whose functions are never instantiated in
// the module (analysed with Public set). Interface conversions and
// assertions inside generic bodies are written in terms of type
// parameters, and must still keep the methods they rely on.
package graph

// Graph is the public interface.
type Graph[N comparable] interface {
	Nodes() []N
}

// Reverse wraps g. The wrapper type is unexported.
func Reverse[N comparable](g Graph[N]) Graph[N] { return reversed[N]{g} }

type reversed[N comparable] struct{ g Graph[N] }

// Nodes is needed for reversed to be a Graph.
func (r reversed[N]) Nodes() []N { return r.g.Nodes() }

// unwrap is reached only through the assertion in Unwrap.
func (r reversed[N]) unwrap() Graph[N] { return r.g }

func (r reversed[N]) unused() {} // want unreachable-func

// Unwrap removes a wrapper, if g is one.
func Unwrap[N comparable](g Graph[N]) Graph[N] {
	if w, ok := g.(interface{ unwrap() Graph[N] }); ok {
		return w.unwrap()
	}
	return g
}

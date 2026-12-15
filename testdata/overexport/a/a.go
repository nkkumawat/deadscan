// Package a exports more than its users need.
package a

// UsedElsewhere is called from main.
func UsedElsewhere() int {
	var l Local
	l.N = OnlyHere() + Limit + len(Names)
	var s Shape = Box{l.N}
	return s.Area() + Box{}.Twice()
}

func OnlyHere() int { return 1 } // want can-unexport

const Limit = 10 // want can-unexport

var Names []string // want can-unexport

type Local struct { // want can-unexport
	N int // want can-unexport
}

// Returned is never named outside this package, but main holds values of
// it, obtained from New. It is not reported.
type Returned struct {
	Value  int
	Hidden int // want can-unexport
}

func New() *Returned { return &Returned{Value: 1, Hidden: 2} }

func (r *Returned) Get() int { return r.Value + r.Hidden + r.Internal() }

func (r *Returned) Internal() int { return 0 } // want can-unexport

// Item is exposed only as the element type of what Items returns.
type Item struct{ Weight int }

func Items() []Item { return nil }

type Shape interface{ Area() int } // want can-unexport

type Box struct{ side int } // want can-unexport

// Area must stay exported: Box is used as a Shape.
func (b Box) Area() int { return b.side }

// Twice is not reported either: Box is converted to an interface, and the
// name might be needed by one.
func (b Box) Twice() int { return 2 * b.side }

// Dead is exported and unused: it is reported as dead, not as
// over-exported.
func Dead() {} // want unreachable-func

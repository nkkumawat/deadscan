// Fixture: methods kept alive by the interfaces their type is used as.
package main

type shape interface {
	area() float64
	isShape() // marker method: never called
}

type square struct{ side float64 }

func (s square) area() float64 { return s.side * s.side } // called through shape
func (square) isShape()        {}                         // needed to satisfy shape
func (square) perimeter() int  { return 0 }               // want unreachable-func

// circle has the methods of shape but is never used as one.
type circle struct{ r float64 } // want unused-type

func (c circle) area() float64 { return c.r } // want unreachable-func
func (circle) isShape()        {}             // want unreachable-func

// tagged is only ever the target of a type assertion.
type tagged interface{ tag() }

type item struct{}

func (item) tag()   {} // needed for the assertion in describe to succeed
func (item) other() {} // want unreachable-func

func describe(v any) bool {
	_, ok := v.(tagged)
	return ok
}

// base is embedded in outer; outer is used as shape, so base's methods are
// needed through promotion.
type base struct{}

func (base) area() float64 { return 1 }
func (base) isShape()      {}
func (base) unused()       {} // want unreachable-func

type outer struct{ base }

func main() {
	var s shape = square{2}
	println(s.area())
	println(describe(item{}))
	s = outer{}
	_ = s
}

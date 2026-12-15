// Fixture: embedded structs, promoted fields and promoted methods.
package main

type base struct {
	id     int
	name   string
	unused int // want unused-field
}

func (b base) describe() string { return b.name }

func (base) never() {} // want unreachable-func

type middle struct {
	base
	depth int
}

// outer reaches base only through promotion. The embedded fields are never
// reported, even though no code names them.
type outer struct {
	*middle
	extra int // want unused-field
}

// lonely is embedded in holder but nothing is ever selected through it.
type lonely struct {
	v int // want unused-field
}

type holder struct {
	lonely
	n int
}

func main() {
	o := outer{middle: &middle{}}
	o.id = 1
	o.depth = 2
	println(o.describe())

	var h holder
	h.n = 1
	println(h.n)
}

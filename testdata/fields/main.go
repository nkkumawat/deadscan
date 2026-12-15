// Fixture: struct fields.
package main

type point struct {
	x, y int
	z    int // want unused-field
}

// pair is only ever built with an unkeyed literal, which sets every field.
type pair struct {
	first  int
	second int
}

// celsius and kelvin are converted into each other, so their fields must
// stay in step.
type celsius struct{ degrees float64 }
type kelvin struct{ degrees float64 }

// writeOnly.n is assigned but never read. A write counts as a use.
type writeOnly struct {
	n     int
	never int // want unused-field
}

// node refers to itself; that does not make it live.
type node struct { // want unused-type
	next *node
}

// payload is only used as the type of a dead field.
type payload struct{ data []byte } // want unused-type

type carrier struct {
	live int
	dead payload // want unused-field
}

func main() {
	p := point{x: 1}
	p.y = 2
	println(p.x)

	q := pair{1, 2}
	_ = q

	c := celsius{degrees: 1}
	k := kelvin(c)
	_ = k

	var w writeOnly
	w.n = 1

	var cr carrier
	println(cr.live)
}

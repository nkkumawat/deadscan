// Fixture: method values and method expressions.
package main

type counter struct{ n int }

func (c *counter) inc() { c.n++ } // used as a method value

func (c *counter) dec() { c.n-- } // used as a method expression

func (c *counter) stored() {} // bound but never called: still referenced

func (c *counter) reset() { c.n = 0 } // want unreachable-func

func main() {
	var c counter
	f := c.inc
	f()
	g := (*counter).dec
	g(&c)
	h := c.stored
	_ = h
	println(c.n)
}

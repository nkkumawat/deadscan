// Fixture: the //deadscan:keep directive.
package main

//deadscan:keep called by the ops team from a debugger
func keptFunc() { helperOfKept() }

// helperOfKept is only called from a kept function.
func helperOfKept() {}

func keptSameLine() {} //deadscan:keep

type keptType struct { //deadscan:keep
	a int
	b int
}

//deadscan:keep
const (
	keptA = 1
	keptB = 2
)

var keptVar int //deadscan:keep

type partly struct {
	used int
	kept int //deadscan:keep
	dead int // want unused-field
}

// deadscan:keep with a space after the slashes is an ordinary comment.
func notKept() {} // want unreachable-func

//deadscan:keeper is not the directive either.
func alsoNotKept() {} // want unreachable-func

var notKeptVar int // want unused-var

func main() {
	p := partly{used: 1}
	println(p.used)
}

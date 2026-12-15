// Fixture: plain dead declarations next to live ones.
package main

import "fmt"

const usedConst = 1
const unusedConst = 2 // want unused-const

var usedVar = "x"
var unusedVar = "y" // want unused-var

type usedType struct{ n int }
type unusedType struct{ n int } // want unused-type

func main() {
	t := usedType{n: usedConst}
	fmt.Println(live(t.n), usedVar)
}

func live(n int) int { return n + 1 }

func dead() {} // want unreachable-func

// deadCaller is dead, and so is everything that only it uses.
func deadCaller() { // want unreachable-func
	dead()
	_ = onlyFromDead
	var _ onlyFromDeadType
}

const onlyFromDead = 3 // want unused-const

type onlyFromDeadType int // want unused-type

func (usedType) deadMethod() {} // want unreachable-func

func (unusedType) method() {} // want unreachable-func

// recursive functions do not keep themselves alive.
func recurse(n int) int { // want unreachable-func
	if n == 0 {
		return 0
	}
	return recurse(n - 1)
}

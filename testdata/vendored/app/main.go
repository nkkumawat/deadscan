// Fixture: app depends on a copy of lib (vendored, no replace directive),
// so references to lib are matched by qualified name, not by position.
package main

import "example.com/vd/lib"

func main() {
	println(lib.Used(lib.Config{Name: "x"}))
}

func appDead() {} // want unreachable-func

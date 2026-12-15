// Fixture: init functions and package initializers are roots, even in a
// package nothing imports.
package registry

// table is never read, but its initializer runs.
var table = build() // want unused-var

func build() map[string]int { return map[string]int{"a": seed} }

const seed = 1

func init() { register() }

func register() {}

func neverCalled() {} // want unreachable-func

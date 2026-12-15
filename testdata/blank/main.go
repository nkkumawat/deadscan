// Fixture: blank identifiers and compile-time interface assertions.
package main

type checker interface{ check() error }

type impl struct{}

func (impl) check() error { return nil }

type ptrImpl struct{}

func (*ptrImpl) check() error { return nil }

// The assertions keep both types and the methods checker needs.
var _ checker = impl{}
var _ checker = (*ptrImpl)(nil)

// An initializer assigned to blank still runs.
var _ = registered()

func registered() int { return 1 }

// A blank function cannot be called, and is never reported; what it
// refers to must keep compiling.
func _() { blankHelper() }

func blankHelper() {}

// unasserted has the method but is never used as a checker.
type unasserted struct{} // want unused-type

func (unasserted) check() error { return nil } // want unreachable-func

func (impl) extra() {} // want unreachable-func

func main() {}

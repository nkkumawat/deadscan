// Fixture: //go:linkname.
package main

import (
	_ "unsafe" // for go:linkname

	_ "example.com/linkname/impl"
)

// pulled is implemented in another package and has no body here.
//
//go:linkname pulled example.com/linkname/impl.realImpl
func pulled() int

// pulledUnused is never called, but a declaration without a body is
// never reported.
//
//go:linkname pulledUnused runtime.nanotime
func pulledUnused() int64

// pushed is made available under another symbol name. No Go code calls it.
//
//go:linkname pushed example.com/linkname/elsewhere.hook
func pushed() int { return 1 }

//go:linkname linkedVar
var linkedVar int

func notLinked() int { return 2 } // want unreachable-func

var notLinkedVar int // want unused-var

func main() { println(pulled()) }

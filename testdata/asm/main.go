// Fixture: assembly.
package main

// implemented has its body in asm.s.
func implemented() int

// neverCalled has no body either; it is never reported.
func neverCalled() int

// declaredOnly has no body and no assembly either (it would be supplied
// by the linker). A declaration without a body is never reported.
func declaredOnly() int

// calledFromAsm is referenced only from asm.s.
func calledFromAsm() {}

var tableFromAsm [4]int

func notInAsm() {} // want unreachable-func

var notInAsmVar int // want unused-var

func main() { println(implemented()) }

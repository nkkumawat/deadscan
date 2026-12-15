// Fixture: functions exported to C or WebAssembly hosts.
package main

//export exportedToC
func exportedToC() {}

//go:wasmexport add
func wasmAdd(a, b int32) int32 { return a + b }

func notExported() {} // want unreachable-func

func main() {}

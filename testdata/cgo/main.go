// Fixture: cgo. Files that import "C" reach the analysis as generated
// code, so nothing declared in them is reported.
package main

/*
static int twice(int x) { return 2 * x; }
*/
import "C"

//export goCallback
func goCallback() {}

func deadInCgoFile() {}

func main() { println(int(C.twice(2)), plain()) }

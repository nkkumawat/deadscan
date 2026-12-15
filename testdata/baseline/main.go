// Fixture: baseline filtering. baseline.txt accepts oldDead and Old.
package main

func oldDead() {} // want unreachable-func

type Old struct{} // want unused-type

func newDead() {} // want unreachable-func

func main() {}

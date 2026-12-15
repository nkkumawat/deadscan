// Fixture: constant groups.
package main

type color int

// green is never referenced, but deleting it would renumber blue.
const (
	red color = iota
	green
	blue
)

// No constant of this group is used.
const (
	unusedA = iota // want unused-const
	unusedB        // want unused-const
)

// Without iota, constants are independent.
const (
	plainUsed   = "a"
	plainUnused = "b" // want unused-const
)

func main() { println(red, blue, plainUsed) }

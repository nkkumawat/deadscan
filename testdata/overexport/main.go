// Fixture: over-exported identifiers.
package main

import "example.com/overexport/a"

// Exported names in package main are never reported: nothing can import
// them.
func Helper() int { return 1 }

func main() {
	r := a.New()
	println(a.UsedElsewhere(), r.Get(), r.Value, Helper())
	for _, it := range a.Items() {
		println(it.Weight)
	}
}

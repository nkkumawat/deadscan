// Fixture: functions reached only as values.
package main

import "sort"

func less(a, b int) bool { return a < b }

func run(f func()) { f() }

func step() {}

func viaTable() {}

type handler func() int

func handle() int { return 1 }

func neverPassed() {} // want unreachable-func

func main() {
	xs := []int{3, 1, 2}
	sort.Slice(xs, func(i, j int) bool { return less(xs[i], xs[j]) })
	run(step)
	table := map[string]func(){"a": viaTable}
	table["a"]()
	var h handler = handle
	println(h())
}

// Fixture: generic functions and types.
package main

// Map is instantiated from main.
func Map[T, U any](xs []T, f func(T) U) []U {
	out := make([]U, 0, len(xs))
	for _, x := range xs {
		out = append(out, f(x))
	}
	return out
}

// Unused is never instantiated.
func Unused[T any](x T) T { return x } // want unreachable-func

type stack[T any] struct {
	items []T
	spare T // want unused-field
}

func (s *stack[T]) push(x T) { s.items = append(s.items, x) }

func (s *stack[T]) pop() T { // want unreachable-func
	x := s.items[len(s.items)-1]
	s.items = s.items[:len(s.items)-1]
	return x
}

// unusedBox is never instantiated.
type unusedBox[T any] struct{ v T } // want unused-type

func (b unusedBox[T]) get() T { return b.v } // want unreachable-func

// marked is a constraint whose method is never called: types passed as a
// type argument still need it.
type marked interface{ mark() }

type token struct{}

func (token) mark()   {} // needed to satisfy the constraint of count
func (token) unused() {} // want unreachable-func

func count[T marked](xs []T) int { return len(xs) }

// keyed is called through a type parameter.
type keyed interface{ key() string }

type entry struct{ k string }

func (e entry) key() string { return e.k }

func keys[T keyed](xs []T) []string {
	return Map(xs, func(x T) string { return x.key() })
}

func main() {
	println(len(Map([]int{1}, func(i int) string { return "" })))
	var s stack[int]
	s.push(1)
	println(count([]token{{}}))
	println(len(keys([]entry{{k: "a"}})))
}

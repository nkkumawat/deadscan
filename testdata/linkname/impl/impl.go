// Package impl holds a function that is reached only by //go:linkname.
package impl

func realImpl() int { return 42 }

func notTargeted() {} // want unreachable-func

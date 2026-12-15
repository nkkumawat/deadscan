// Package impl is not public: its exports are judged by use.
package impl

// Used is called from the public API.
func Used() int { return OnlyHere() }

// OnlyHere is exported for no reason.
func OnlyHere() int { return 1 } // want can-unexport

// Unused is exported but nothing calls it.
func Unused() {} // want unreachable-func

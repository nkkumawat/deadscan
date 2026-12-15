// Package lib is used by the app module of the same workspace.
package lib

// Used is called from another module.
func Used() int { return helper() + Limit }

// Limit is only used inside this package.
const Limit = 3 // want can-unexport

func helper() int { return 1 }

// Unused is exported, but no module in the workspace calls it.
func Unused() int { return 2 } // want unreachable-func

// UnusedType is never referenced.
type UnusedType struct{} // want unused-type

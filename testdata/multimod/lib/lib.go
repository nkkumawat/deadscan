// Package lib is a separate module, wired to app with a replace directive.
package lib

// Config is used by the app module.
type Config struct {
	Name  string
	Level int // want can-unexport
	spare int // want unused-field
}

// Used is called from the app module.
func Used(c Config) int { return len(c.Name) + c.Level }

// Unused is exported, but nothing calls it.
func Unused() {} // want unreachable-func

// MaxLevel is never referenced.
var MaxLevel = 9 // want unused-var

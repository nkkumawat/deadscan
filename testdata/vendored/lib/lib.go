// Package lib is used by app, which builds against a vendored copy.
package lib

// Config is used by app.
type Config struct {
	Name  string
	spare int // want unused-field
}

// Used is called by app through the vendored copy.
func Used(c Config) int { return len(c.Name) + helper() }

func helper() int { return 1 }

// Unused is not called by anything.
func Unused() {} // want unreachable-func

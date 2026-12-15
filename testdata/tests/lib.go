// Fixture: tests as roots (analysed with Tests set).
package lib

// Exported is used by the external test package.
func Exported() int { return helper() }

func helper() int { return 1 }

// onlyInTests is called only from a test.
func onlyInTests() int { return 1 }

// OnlyInternalTest is used only by the in-package test.
func OnlyInternalTest() int { return 1 } // want can-unexport

func dead() {} // want unreachable-func

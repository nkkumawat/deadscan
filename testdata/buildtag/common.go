// Fixture: declarations that are live under only one build-tag set.
package main

// featureHelper is used only when the "feature" tag is set.
func featureHelper() int { return 1 }

// fallbackHelper is used only when it is not.
func fallbackHelper() int { return 2 }

func deadEverywhere() {} // want unreachable-func

func main() {}

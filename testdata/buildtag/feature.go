//go:build feature

package main

func init() { println(featureHelper()) }

// featureDead is dead in the only tag set that includes this file.
func featureDead() {} // want unreachable-func

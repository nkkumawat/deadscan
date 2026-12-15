//go:build !feature

package main

func init() { println(fallbackHelper()) }

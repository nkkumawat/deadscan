package main

import "example.com/ws/lib"

func main() {
	println(lib.Used())
}

func appDead() {} // want unreachable-func

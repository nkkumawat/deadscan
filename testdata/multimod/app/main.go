package main

import "example.com/mm/lib"

func main() {
	var c lib.Config
	c.Name = "x"
	println(lib.Used(c))
}

func appDead() {} // want unreachable-func

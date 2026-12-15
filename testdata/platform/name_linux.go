package main

func name() int { return linuxHelper() }

func linuxDead() {} // want unreachable-func

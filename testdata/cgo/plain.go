package main

func plain() int { return 1 }

func deadInPlainFile() {} // want unreachable-func

// Fixture: declarations that are live on only one platform.
package main

func linuxHelper() int { return 1 }

func windowsHelper() int { return 2 }

func deadEverywhere() {} // want unreachable-func

func main() { println(name()) }

// Fixture: methods that exist to be found rather than called.
package main

import "fmt"

// noCopy is the idiom go vet's copylocks check looks for.
type noCopy struct{}

func (*noCopy) Lock()   {}
func (*noCopy) Unlock() {}

type guarded struct {
	_ noCopy
	n int
}

// halfLock has no Unlock, so it is not the idiom.
type halfLock struct{}

func (*halfLock) Lock() {} // want unreachable-func

// service is passed to fmt as an empty interface: its exported methods can
// be called by reflection.
type service struct{}

func (service) Ping() string { return "pong" }

func (service) internal() {} // want unreachable-func

// quiet never becomes an interface value.
type quiet struct{}

func (quiet) Ping() string { return "" } // want unreachable-func

func main() {
	var g guarded
	g.n++
	var h halfLock
	_ = &h
	var q quiet
	_ = q
	fmt.Println(service{})
}

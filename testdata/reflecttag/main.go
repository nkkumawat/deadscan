// Fixture: struct tags and reflection-based APIs.
package main

import (
	"encoding/json"
	"fmt"
	"os"
)

// row is never passed to a reflection-based API in this program, but its
// tagged fields are kept anyway: something outside may map them.
type row struct {
	ID   int    `db:"id"`
	note string // want unused-field
}

// plain has no tags and never reaches reflection.
type plain struct {
	used   int
	unused int // want unused-field
}

// reflected has no tags, but values of it are passed to encoding/json.
type reflected struct {
	Title string
	inner nested
	list  []element
}

type nested struct{ depth int }

type element struct{ weight int }

// printed is only ever passed to fmt, which reads fields by reflection.
type printed struct{ a, b int }

// decoded is filled in through a pointer.
type decoded struct{ Value string }

func main() {
	var r row
	_ = r

	p := plain{used: 1}
	println(p.used)

	json.NewEncoder(os.Stdout).Encode(reflected{})
	fmt.Printf("%+v\n", printed{})

	var d decoded
	json.Unmarshal([]byte(`{}`), &d)
}

// encoder stands for an API that takes a non-empty interface and encodes
// the value by reflection (encoding/gob behind a marker interface, say).
type message interface{ isMessage() }

// fact is only ever used as a message. Its exported fields may be read by
// an encoder, so they are kept; an unexported field cannot be.
type fact struct {
	Subject string
	Count   int
	scratch int // want unused-field
}

func (*fact) isMessage() {}

func send(m message) { fmt.Println(m != nil) }

func init() { send(&fact{}) }

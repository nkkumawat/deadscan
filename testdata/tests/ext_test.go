package lib_test

import (
	"fmt"
	"testing"

	lib "example.com/tests"
)

func TestExported(t *testing.T) {
	if lib.Exported() != 1 {
		t.Fatal()
	}
}

func ExampleExported() {
	fmt.Println(lib.Exported())
	// Output: 1
}

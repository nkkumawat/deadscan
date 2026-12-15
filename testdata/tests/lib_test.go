package lib

import "testing"

func TestOnly(t *testing.T) {
	if onlyInTests() != OnlyInternalTest() {
		t.Fatal(testHelper())
	}
}

func BenchmarkOnly(b *testing.B) { benchHelper() }

func FuzzOnly(f *testing.F) { fuzzHelper() }

func testHelper() string { return "x" }
func benchHelper()       {}
func fuzzHelper()        {}

func unusedTestHelper() {} // want unreachable-func

// Testlike is not a test: the name continues in lower case.
func Testlike() {} // want unreachable-func

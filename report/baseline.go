package report

import (
	"bufio"
	"fmt"
	"io"
	"sort"
	"strings"
)

// A Baseline is a set of accepted findings. Findings are identified by
// kind and qualified name, not by position, so a baseline survives edits
// that move code around.
type Baseline map[string]struct{}

func baselineKey(f Finding) string { return string(f.Kind) + " " + f.Name }

// ReadBaseline parses a baseline: one "kind name" per line. Blank lines and
// lines starting with # are ignored.
func ReadBaseline(r io.Reader) (Baseline, error) {
	b := Baseline{}
	sc := bufio.NewScanner(r)
	sc.Buffer(make([]byte, 0, 64*1024), 1024*1024)
	for n := 1; sc.Scan(); n++ {
		line := strings.TrimSpace(sc.Text())
		if line == "" || strings.HasPrefix(line, "#") {
			continue
		}
		fields := strings.Fields(line)
		if len(fields) != 2 {
			return nil, fmt.Errorf("baseline line %d: want \"kind name\", got %q", n, line)
		}
		if _, err := ParseKind(fields[0]); err != nil {
			return nil, fmt.Errorf("baseline line %d: %v", n, err)
		}
		b[fields[0]+" "+fields[1]] = struct{}{}
	}
	return b, sc.Err()
}

// WriteBaseline writes the findings as a baseline, sorted and without
// duplicates.
func WriteBaseline(w io.Writer, fs []Finding) error {
	seen := map[string]bool{}
	var keys []string
	for _, f := range fs {
		if k := baselineKey(f); !seen[k] {
			seen[k] = true
			keys = append(keys, k)
		}
	}
	sort.Strings(keys)
	if _, err := fmt.Fprintln(w, "# deadscan baseline: findings listed here are not reported."); err != nil {
		return err
	}
	for _, k := range keys {
		if _, err := fmt.Fprintln(w, k); err != nil {
			return err
		}
	}
	return nil
}

// Filter returns the findings that are not in the baseline.
func (b Baseline) Filter(fs []Finding) []Finding {
	out := make([]Finding, 0, len(fs))
	for _, f := range fs {
		if _, ok := b[baselineKey(f)]; !ok {
			out = append(out, f)
		}
	}
	return out
}

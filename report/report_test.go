package report

import (
	"bytes"
	"encoding/json"
	"go/token"
	"path/filepath"
	"strings"
	"testing"
)

func sample() []Finding {
	base := filepath.FromSlash("/repo")
	return []Finding{
		{Kind: UnusedField, Name: "m/p.T.f", Package: "m/p", Reason: "never referenced",
			Pos: token.Position{Filename: filepath.Join(base, "p", "b.go"), Line: 3, Column: 2}},
		{Kind: CanUnexport, Name: "m/p.Helper", Package: "m/p", Reason: "referenced only inside package p",
			Pos: token.Position{Filename: filepath.Join(base, "p", "a.go"), Line: 10, Column: 6}},
		{Kind: UnreachableFunc, Name: "m/p.dead", Package: "m/p", Reason: "unreachable from any root",
			Pos: token.Position{Filename: filepath.Join(base, "p", "a.go"), Line: 2, Column: 6}},
		{Kind: UnusedVar, Name: "x/q.v", Package: "x/q", Reason: "never referenced",
			Pos: token.Position{Filename: filepath.FromSlash("/elsewhere/q.go"), Line: 1, Column: 5}},
	}
}

func TestSortAndText(t *testing.T) {
	fs := sample()
	Sort(fs)
	var buf bytes.Buffer
	if err := WriteText(&buf, fs, filepath.FromSlash("/repo")); err != nil {
		t.Fatal(err)
	}
	want := strings.Join([]string{
		filepath.FromSlash("/elsewhere/q.go") + ":1:5: unused-var: x/q.v (never referenced)",
		"p/a.go:2:6: unreachable-func: m/p.dead (unreachable from any root)",
		"p/a.go:10:6: can-unexport: m/p.Helper (referenced only inside package p)",
		"p/b.go:3:2: unused-field: m/p.T.f (never referenced)",
		"",
	}, "\n")
	if buf.String() != want {
		t.Errorf("text output:\n%s\nwant:\n%s", buf.String(), want)
	}
}

func TestJSON(t *testing.T) {
	fs := sample()
	Sort(fs)
	var buf bytes.Buffer
	if err := WriteJSON(&buf, fs, filepath.FromSlash("/repo")); err != nil {
		t.Fatal(err)
	}
	var got []map[string]any
	if err := json.Unmarshal(buf.Bytes(), &got); err != nil {
		t.Fatal(err)
	}
	if len(got) != 4 {
		t.Fatalf("got %d findings", len(got))
	}
	f := got[1]
	if f["kind"] != "unreachable-func" || f["name"] != "m/p.dead" || f["file"] != "p/a.go" ||
		f["line"] != 2.0 || f["column"] != 6.0 || f["package"] != "m/p" || f["reason"] == "" {
		t.Errorf("unexpected finding: %v", f)
	}

	buf.Reset()
	if err := WriteJSON(&buf, nil, ""); err != nil {
		t.Fatal(err)
	}
	if strings.TrimSpace(buf.String()) != "[]" {
		t.Errorf("no findings should encode as [], got %q", buf.String())
	}
}

func TestSARIF(t *testing.T) {
	fs := sample()
	Sort(fs)
	var buf bytes.Buffer
	if err := WriteSARIF(&buf, fs, filepath.FromSlash("/repo")); err != nil {
		t.Fatal(err)
	}
	var log sarifLog
	if err := json.Unmarshal(buf.Bytes(), &log); err != nil {
		t.Fatal(err)
	}
	if log.Version != "2.1.0" || len(log.Runs) != 1 {
		t.Fatalf("bad log header: %+v", log)
	}
	run := log.Runs[0]
	if run.Tool.Driver.Name != "deadscan" || len(run.Tool.Driver.Rules) != len(Kinds()) {
		t.Errorf("bad driver: %+v", run.Tool.Driver)
	}
	if len(run.Results) != 4 {
		t.Fatalf("got %d results", len(run.Results))
	}
	for _, r := range run.Results {
		if run.Tool.Driver.Rules[r.RuleIndex].ID != r.RuleID {
			t.Errorf("ruleIndex %d does not match ruleId %s", r.RuleIndex, r.RuleID)
		}
	}
	if uri := run.Results[0].Locations[0].Physical.Artifact.URI; !strings.HasPrefix(uri, "file://") {
		t.Errorf("file outside base should have an absolute URI, got %s", uri)
	}
	r := run.Results[2]
	if r.RuleID != "can-unexport" || r.Level != "note" ||
		r.Locations[0].Physical.Artifact.URI != "p/a.go" ||
		r.Locations[0].Physical.Region.StartLine != 10 {
		t.Errorf("unexpected result: %+v", r)
	}
}

func TestBaseline(t *testing.T) {
	fs := sample()
	Sort(fs)
	var buf bytes.Buffer
	if err := WriteBaseline(&buf, fs[:2]); err != nil {
		t.Fatal(err)
	}
	b, err := ReadBaseline(&buf)
	if err != nil {
		t.Fatal(err)
	}
	// A baseline entry matches wherever the declaration has moved to.
	moved := sample()
	Sort(moved)
	for i := range moved {
		moved[i].Pos.Line += 100
	}
	got := b.Filter(moved)
	if len(got) != 2 || got[0].Name != "m/p.Helper" || got[1].Name != "m/p.T.f" {
		t.Errorf("filtered findings: %+v", got)
	}

	for _, bad := range []string{"unused-var", "bogus-kind m/p.x", "unused-var a b"} {
		if _, err := ReadBaseline(strings.NewReader(bad)); err == nil {
			t.Errorf("baseline %q: want error", bad)
		}
	}
	if b, err := ReadBaseline(strings.NewReader("# comment\n\nunused-var m/p.x\n")); err != nil || len(b) != 1 {
		t.Errorf("got %v, %v", b, err)
	}
}

func TestParseKind(t *testing.T) {
	for _, k := range Kinds() {
		if got, err := ParseKind(string(k)); err != nil || got != k {
			t.Errorf("ParseKind(%q) = %q, %v", k, got, err)
		}
	}
	if _, err := ParseKind("nope"); err == nil {
		t.Error("want error for unknown kind")
	}
}

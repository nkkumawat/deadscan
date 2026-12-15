// Package report defines the findings deadscan produces and writes them as
// text, JSON or SARIF.
package report

import (
	"fmt"
	"go/token"
	"path/filepath"
	"sort"
	"strings"
)

// Kind is the category of a finding.
type Kind string

const (
	// UnreachableFunc is a function or method no root can reach.
	UnreachableFunc Kind = "unreachable-func"
	// UnusedType is a package-level type that live code never refers to.
	UnusedType Kind = "unused-type"
	// UnusedConst is a package-level constant that live code never refers to.
	UnusedConst Kind = "unused-const"
	// UnusedVar is a package-level variable that live code never refers to.
	UnusedVar Kind = "unused-var"
	// UnusedField is a struct field that live code never refers to.
	UnusedField Kind = "unused-field"
	// CanUnexport is a live exported identifier that is referenced only
	// inside its own package.
	CanUnexport Kind = "can-unexport"
)

var kinds = []struct {
	kind Kind
	desc string
}{
	{UnreachableFunc, "Function or method is unreachable from every root"},
	{UnusedType, "Type is never referenced by live code"},
	{UnusedConst, "Constant is never referenced by live code"},
	{UnusedVar, "Variable is never referenced by live code"},
	{UnusedField, "Struct field is never referenced by live code"},
	{CanUnexport, "Exported identifier is referenced only inside its own package and can be unexported"},
}

// Kinds returns every kind, in a fixed order.
func Kinds() []Kind {
	out := make([]Kind, len(kinds))
	for i, k := range kinds {
		out[i] = k.kind
	}
	return out
}

// ParseKind converts the textual form of a kind.
func ParseKind(s string) (Kind, error) {
	for _, k := range kinds {
		if string(k.kind) == s {
			return k.kind, nil
		}
	}
	names := make([]string, len(kinds))
	for i, k := range kinds {
		names[i] = string(k.kind)
	}
	return "", fmt.Errorf("unknown kind %q (want one of %s)", s, strings.Join(names, ", "))
}

// A Finding is one declaration that can be deleted or unexported.
type Finding struct {
	Kind    Kind
	Name    string // fully qualified: pkg.Name, pkg.Type.Method, pkg.Type.field
	Pos     token.Position
	Package string // import path
	Reason  string
}

// Sort orders findings by position, then kind, then name.
func Sort(fs []Finding) {
	sort.SliceStable(fs, func(i, j int) bool {
		a, b := fs[i], fs[j]
		switch {
		case a.Pos.Filename != b.Pos.Filename:
			return a.Pos.Filename < b.Pos.Filename
		case a.Pos.Line != b.Pos.Line:
			return a.Pos.Line < b.Pos.Line
		case a.Pos.Column != b.Pos.Column:
			return a.Pos.Column < b.Pos.Column
		case a.Kind != b.Kind:
			return a.Kind < b.Kind
		}
		return a.Name < b.Name
	})
}

// relative returns file relative to base, with forward slashes, if file
// lies under base; otherwise it returns file unchanged.
func relative(base, file string) (string, bool) {
	if base == "" {
		return file, false
	}
	rel, err := filepath.Rel(base, file)
	if err != nil || rel == ".." || strings.HasPrefix(rel, ".."+string(filepath.Separator)) {
		return file, false
	}
	return filepath.ToSlash(rel), true
}

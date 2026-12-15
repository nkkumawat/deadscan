package load

import (
	"path/filepath"
	"regexp"
	"strings"
)

// A Matcher reports whether a package, given its import path and directory,
// matches any of a list of go-list-style patterns.
type Matcher func(pkgPath, dir string) bool

// NewMatcher compiles patterns. Patterns that begin with "." or are absolute
// paths are directory patterns, resolved against root. All others are import
// path patterns in which "..." matches any string, as in the go command.
func NewMatcher(root string, patterns []string) Matcher {
	type dirPat struct {
		dir       string
		recursive bool
	}
	var dirs []dirPat
	var res []*regexp.Regexp
	all := false
	for _, p := range patterns {
		switch {
		case p == "all" || p == "...":
			all = true
		case isDirPattern(p):
			d := filepath.FromSlash(p)
			rec := false
			if base := filepath.Base(d); base == "..." {
				rec = true
				d = filepath.Dir(d)
			}
			if !filepath.IsAbs(d) {
				d = filepath.Join(root, d)
			}
			dirs = append(dirs, dirPat{filepath.Clean(d), rec})
		default:
			res = append(res, importPattern(p))
		}
	}
	return func(pkgPath, dir string) bool {
		if all {
			return true
		}
		dir = filepath.Clean(dir)
		for _, d := range dirs {
			if dir == d.dir {
				return true
			}
			if d.recursive && strings.HasPrefix(dir, strings.TrimSuffix(d.dir, string(filepath.Separator))+string(filepath.Separator)) {
				return true
			}
		}
		for _, re := range res {
			if re.MatchString(pkgPath) {
				return true
			}
		}
		return false
	}
}

func isDirPattern(p string) bool {
	return p == "." || p == ".." || strings.HasPrefix(p, "./") || strings.HasPrefix(p, "../") ||
		strings.HasPrefix(p, `.\`) || strings.HasPrefix(p, `..\`) || filepath.IsAbs(p)
}

// importPattern translates an import path pattern to a regexp, following
// the go command: "..." matches any string, and a trailing "/..." also
// matches the path without it.
func importPattern(p string) *regexp.Regexp {
	re := regexp.QuoteMeta(p)
	re = strings.ReplaceAll(re, `\.\.\.`, `.*`)
	if strings.HasSuffix(re, `/.*`) {
		re = strings.TrimSuffix(re, `/.*`) + `(/.*)?`
	}
	return regexp.MustCompile(`^` + re + `$`)
}

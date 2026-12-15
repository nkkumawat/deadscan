// Package load discovers the Go modules under a directory and loads their
// packages with full syntax and type information.
package load

import (
	"bufio"
	"bytes"
	"context"
	"errors"
	"fmt"
	"go/token"
	"io/fs"
	"os"
	"os/exec"
	"path/filepath"
	"sort"
	"strings"

	"golang.org/x/tools/go/packages"
)

// A module is a Go module found on disk.
type module struct {
	Path string // module path
	Dir  string // absolute directory holding go.mod
}

// A Group is a set of modules loaded by one go list invocation: either all
// modules of a workspace, or a single module.
type Group struct {
	Dir      string   // directory go list runs in
	Patterns []string // patterns matching every package of the group
	modules  []module
}

// A Layout describes every module group under a root directory.
type Layout struct {
	Root   string // absolute, symlink-free
	Groups []Group

	dirs  map[string]bool // module directories
	paths map[string]bool // module paths
}

// A Variant is one build configuration.
type Variant struct {
	Tags   []string
	GOOS   string // empty means the host default
	GOARCH string
}

func (v Variant) String() string {
	s := "default platform"
	if v.GOOS != "" {
		s = v.GOOS + "/" + v.GOARCH
	}
	if len(v.Tags) > 0 {
		s += " tags=" + strings.Join(v.Tags, ",")
	}
	return s
}

// Class says how a loaded package relates to the modules under analysis.
type Class int

const (
	// External packages belong to the standard library or a dependency.
	External Class = iota
	// Local packages are loaded from the source tree of a module under
	// analysis.
	Local
	// Shadow packages belong to a module under analysis by module path, but
	// were loaded from a different copy (module cache or vendor directory).
	Shadow
)

// A Unit is the result of loading one group under one variant.
type Unit struct {
	Fset  *token.FileSet
	Pkgs  []*packages.Package // every package in the import graph, sorted by ID
	Local []*packages.Package // the subset classified Local
}

// env returns the environment for go commands. GOPROXY=off guarantees that
// no go command started by this package uses the network.
func env(v Variant) []string {
	e := append(os.Environ(), "GOPROXY=off")
	if v.GOOS != "" {
		e = append(e, "GOOS="+v.GOOS, "GOARCH="+v.GOARCH)
	}
	return e
}

func goOutput(ctx context.Context, dir string, args ...string) (string, error) {
	cmd := exec.CommandContext(ctx, "go", args...)
	cmd.Dir = dir
	cmd.Env = append(env(Variant{}), "PWD="+dir)
	var stderr bytes.Buffer
	cmd.Stderr = &stderr
	out, err := cmd.Output()
	if err != nil {
		return "", fmt.Errorf("go %s: %v: %s", strings.Join(args, " "), err, strings.TrimSpace(stderr.String()))
	}
	return strings.TrimSpace(string(out)), nil
}

// Discover finds the module groups under dir.
func Discover(ctx context.Context, dir string) (*Layout, error) {
	root, err := filepath.Abs(dir)
	if err != nil {
		return nil, err
	}
	if r, err := filepath.EvalSymlinks(root); err == nil {
		root = r
	}
	if st, err := os.Stat(root); err != nil {
		return nil, err
	} else if !st.IsDir() {
		return nil, fmt.Errorf("%s is not a directory", root)
	}
	l := &Layout{Root: root, dirs: map[string]bool{}, paths: map[string]bool{}}

	// A workspace at the root forms one group.
	if _, err := os.Stat(filepath.Join(root, "go.work")); err == nil {
		out, err := goOutput(ctx, root, "list", "-m", "-f", "{{.Path}}\t{{.Dir}}")
		if err != nil {
			return nil, err
		}
		g := Group{Dir: root}
		for _, line := range strings.Split(out, "\n") {
			path, mdir, ok := strings.Cut(strings.TrimSpace(line), "\t")
			if !ok || mdir == "" {
				continue
			}
			mdir = filepath.Clean(mdir)
			g.modules = append(g.modules, module{Path: path, Dir: mdir})
			g.Patterns = append(g.Patterns, dirPattern(root, mdir))
		}
		if len(g.modules) > 0 {
			l.add(g)
		}
	}

	// Every other go.mod under the root is a group of its own.
	err = filepath.WalkDir(root, func(p string, d fs.DirEntry, err error) error {
		if err != nil {
			if d != nil && d.IsDir() {
				return filepath.SkipDir // unreadable directory
			}
			return nil
		}
		if d.IsDir() {
			if p != root && skipDir(d.Name()) {
				return filepath.SkipDir
			}
			return nil
		}
		if d.Name() != "go.mod" {
			return nil
		}
		mdir := filepath.Dir(p)
		if l.dirs[mdir] {
			return nil
		}
		path, err := modulePath(p)
		if err != nil {
			return err
		}
		l.add(Group{Dir: mdir, Patterns: []string{"./..."}, modules: []module{{Path: path, Dir: mdir}}})
		return nil
	})
	if err != nil {
		return nil, err
	}

	// No module below the root: the root may lie inside one.
	if len(l.Groups) == 0 {
		gomod, err := goOutput(ctx, root, "env", "GOMOD")
		if err != nil {
			return nil, err
		}
		if gomod == "" || gomod == os.DevNull {
			return nil, fmt.Errorf("no Go module found in or under %s", root)
		}
		path, err := modulePath(gomod)
		if err != nil {
			return nil, err
		}
		mdir := filepath.Dir(gomod)
		l.add(Group{Dir: mdir, Patterns: []string{"./..."}, modules: []module{{Path: path, Dir: mdir}}})
	}

	sort.SliceStable(l.Groups, func(i, j int) bool { return l.Groups[i].Dir < l.Groups[j].Dir })
	return l, nil
}

func (l *Layout) add(g Group) {
	for _, m := range g.modules {
		l.dirs[m.Dir] = true
		l.paths[m.Path] = true
	}
	l.Groups = append(l.Groups, g)
}

func skipDir(name string) bool {
	switch name {
	case "vendor", "testdata", "node_modules":
		return true
	}
	return strings.HasPrefix(name, ".") || strings.HasPrefix(name, "_")
}

// dirPattern returns the go list pattern for every package under mdir, as
// seen from root.
func dirPattern(root, mdir string) string {
	rel, err := filepath.Rel(root, mdir)
	if err != nil || rel == ".." || strings.HasPrefix(rel, ".."+string(filepath.Separator)) {
		return filepath.ToSlash(mdir) + "/..."
	}
	if rel == "." {
		return "./..."
	}
	return "./" + filepath.ToSlash(rel) + "/..."
}

// modulePath extracts the module path from a go.mod file.
func modulePath(gomod string) (string, error) {
	f, err := os.Open(gomod)
	if err != nil {
		return "", err
	}
	defer f.Close()
	sc := bufio.NewScanner(f)
	for sc.Scan() {
		line := sc.Text()
		if i := strings.Index(line, "//"); i >= 0 {
			line = line[:i]
		}
		fields := strings.Fields(line)
		if len(fields) >= 2 && fields[0] == "module" {
			return strings.Trim(fields[1], "\"`"), nil
		}
	}
	if err := sc.Err(); err != nil {
		return "", err
	}
	return "", fmt.Errorf("%s: no module directive", gomod)
}

// Classify reports how p relates to the modules of the layout.
func (l *Layout) Classify(p *packages.Package) Class {
	m := p.Module
	if m == nil {
		return External
	}
	if m.Main || (m.Dir != "" && l.dirs[filepath.Clean(m.Dir)]) {
		return Local
	}
	if l.paths[m.Path] {
		return Shadow
	}
	return External
}

// offlineHint is appended to load errors, whose most common cause is a
// dependency that is not in the module cache.
const offlineHint = "deadscan needs every package to load and type-check, and does not use the network: " +
	"if a dependency is missing, run 'go mod download' in each module first"

const mode = packages.NeedName | packages.NeedFiles | packages.NeedCompiledGoFiles |
	packages.NeedImports | packages.NeedDeps | packages.NeedTypes | packages.NeedSyntax |
	packages.NeedTypesInfo | packages.NeedTypesSizes | packages.NeedModule

// Load loads every package of group g, and all their dependencies, under
// variant v. It fails if any package has errors: partial type information
// cannot support a claim that something is unused.
func (l *Layout) Load(ctx context.Context, g Group, v Variant, tests bool) (*Unit, error) {
	fset := token.NewFileSet()
	cfg := &packages.Config{
		Mode:    mode,
		Context: ctx,
		Dir:     g.Dir,
		Env:     env(v),
		Fset:    fset,
		Tests:   tests,
	}
	if len(v.Tags) > 0 {
		cfg.BuildFlags = []string{"-tags=" + strings.Join(v.Tags, ",")}
	}
	initial, err := packages.Load(cfg, g.Patterns...)
	if err != nil {
		return nil, fmt.Errorf("loading %s (%s): %w\n%s", g.Dir, v, err, offlineHint)
	}
	if err := ctx.Err(); err != nil {
		return nil, err
	}

	u := &Unit{Fset: fset}
	var errs []string
	packages.Visit(initial, nil, func(p *packages.Package) {
		u.Pkgs = append(u.Pkgs, p)
		for _, e := range p.Errors {
			errs = append(errs, e.Error())
		}
	})
	if len(errs) > 0 {
		sort.Strings(errs)
		const max = 10
		n := len(errs)
		if n > max {
			errs = append(errs[:max], fmt.Sprintf("... and %d more", n-max))
		}
		return nil, fmt.Errorf("loading %s (%s): %d package error(s):\n\t%s\n%s",
			g.Dir, v, n, strings.Join(errs, "\n\t"), offlineHint)
	}
	sort.Slice(u.Pkgs, func(i, j int) bool { return u.Pkgs[i].ID < u.Pkgs[j].ID })
	for _, p := range u.Pkgs {
		if l.Classify(p) == Local {
			u.Local = append(u.Local, p)
		}
	}
	return u, nil
}

// ParsePlatform splits "os/arch".
func ParsePlatform(s string) (goos, goarch string, err error) {
	goos, goarch, ok := strings.Cut(s, "/")
	if !ok || goos == "" || goarch == "" || strings.Contains(goarch, "/") {
		return "", "", errors.New("platform must be os/arch, got " + fmt.Sprintf("%q", s))
	}
	return goos, goarch, nil
}

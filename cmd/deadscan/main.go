// Command deadscan reports dead code and over-exported identifiers in a Go
// codebase.
//
// Usage:
//
//	deadscan [flags] [packages]
//
// It exits with status 0 if there are no new findings, 1 if there are, and
// 2 if the analysis could not be completed.
package main

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"io"
	"os"
	"os/signal"
	"path/filepath"
	"strings"

	"github.com/nkkumawat/deadscan"
	"github.com/nkkumawat/deadscan/report"
)

func main() {
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt)
	defer stop()
	os.Exit(run(ctx, os.Args[1:], os.Stdout, os.Stderr))
}

// multi is a repeatable string flag.
type multi []string

func (m *multi) String() string     { return strings.Join(*m, " ") }
func (m *multi) Set(s string) error { *m = append(*m, s); return nil }

const usage = `usage: deadscan [flags] [packages]

Reports code that can be deleted or unexported. Packages are go list
patterns selecting what to report on (default ./...); every module in or
under the current directory is always analysed for evidence of use.

Flags:
`

func run(ctx context.Context, args []string, stdout, stderr io.Writer) int {
	fs := flag.NewFlagSet("deadscan", flag.ContinueOnError)
	fs.SetOutput(stderr)
	fs.Usage = func() {
		fmt.Fprint(stderr, usage)
		fs.PrintDefaults()
	}
	var (
		dir           = fs.String("C", "", "analyse the codebase rooted at `dir` instead of the current directory")
		tests         = fs.Bool("test", false, "include test files, with tests, benchmarks, fuzz tests and examples as roots")
		format        = fs.String("format", "text", "output `format`: text, json or sarif")
		baseline      = fs.String("baseline", "", "ignore the findings listed in `file`")
		writeBaseline = fs.Bool("write-baseline", false, "write the current findings to the baseline file and exit 0")
		kindList      = fs.String("kinds", "", "comma-separated `list` of finding kinds to report (default all): "+kindNames())
		public        multi
		tags          multi
		platforms     multi
	)
	fs.Var(&public, "public", "treat packages matching `pattern` as public API (repeatable)")
	fs.Var(&tags, "tags", "analyse with this comma-separated build-tag `set` (repeatable, one set per use)")
	fs.Var(&platforms, "platform", "analyse for `os/arch` (repeatable)")
	if err := fs.Parse(args); err != nil {
		if errors.Is(err, flag.ErrHelp) {
			return 0
		}
		return 2
	}
	fail := func(err error) int {
		fmt.Fprintf(stderr, "deadscan: %v\n", err)
		return 2
	}

	var write func(io.Writer, []report.Finding, string) error
	switch *format {
	case "text":
		write = report.WriteText
	case "json":
		write = report.WriteJSON
	case "sarif":
		write = report.WriteSARIF
	default:
		return fail(fmt.Errorf("unknown format %q (want text, json or sarif)", *format))
	}
	kinds := map[report.Kind]bool{}
	for _, s := range splitList(*kindList) {
		k, err := report.ParseKind(s)
		if err != nil {
			return fail(err)
		}
		kinds[k] = true
	}
	if *writeBaseline && *baseline == "" {
		return fail(errors.New("--write-baseline requires --baseline file"))
	}

	cfg := deadscan.Config{
		Dir:      *dir,
		Patterns: fs.Args(),
		Tests:    *tests,
		Public:   public,
		GOOSARCH: platforms,
	}
	for _, set := range tags {
		cfg.BuildTags = append(cfg.BuildTags, splitList(set))
	}

	findings, err := deadscan.Analyze(ctx, cfg)
	if err != nil {
		return fail(err)
	}
	if len(kinds) > 0 {
		kept := findings[:0]
		for _, f := range findings {
			if kinds[f.Kind] {
				kept = append(kept, f)
			}
		}
		findings = kept
	}

	if *writeBaseline {
		f, err := os.Create(*baseline)
		if err != nil {
			return fail(err)
		}
		if err := report.WriteBaseline(f, findings); err != nil {
			f.Close()
			return fail(err)
		}
		if err := f.Close(); err != nil {
			return fail(err)
		}
		fmt.Fprintf(stderr, "deadscan: wrote %d finding(s) to %s\n", len(findings), *baseline)
		return 0
	}
	if *baseline != "" {
		f, err := os.Open(*baseline)
		if err != nil {
			return fail(err)
		}
		b, err := report.ReadBaseline(f)
		f.Close()
		if err != nil {
			return fail(fmt.Errorf("%s: %v", *baseline, err))
		}
		findings = b.Filter(findings)
	}

	// File names are shown relative to the analysed directory.
	base := *dir
	if base == "" {
		base = "."
	}
	if abs, err := filepath.Abs(base); err == nil {
		base = abs
		if real, err := filepath.EvalSymlinks(abs); err == nil {
			base = real
		}
	}
	if err := write(stdout, findings, base); err != nil {
		return fail(err)
	}
	if len(findings) > 0 {
		return 1
	}
	return 0
}

func splitList(s string) []string {
	var out []string
	for _, f := range strings.Split(s, ",") {
		if f = strings.TrimSpace(f); f != "" {
			out = append(out, f)
		}
	}
	return out
}

func kindNames() string {
	var names []string
	for _, k := range report.Kinds() {
		names = append(names, string(k))
	}
	return strings.Join(names, ", ")
}

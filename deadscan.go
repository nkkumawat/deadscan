// Package deadscan finds dead code and over-exported identifiers across a
// whole Go codebase, including repositories that hold several modules.
//
// It reports functions and methods that no root can reach, package-level
// types, constants, variables and struct fields that live code never refers
// to, and exported identifiers that are referenced only inside their own
// package. When it cannot tell whether something is used, it does not
// report it.
package deadscan

import (
	"context"
	"fmt"

	"github.com/nkkumawat/deadscan/internal/load"
	"github.com/nkkumawat/deadscan/report"
)

// Config selects what to analyse and how.
type Config struct {
	// Dir is the root of the codebase. Every module in or under it is
	// loaded. The default is the current directory.
	Dir string
	// Patterns are go list patterns selecting the packages to report
	// findings for. Directory patterns are relative to Dir. Evidence of use
	// is always gathered from every package of every module, whatever the
	// patterns. The default is ./...
	Patterns []string
	// Tests makes test files part of the analysis and Test, Benchmark, Fuzz
	// and Example functions roots.
	Tests bool
	// Public lists package patterns treated as public API: their exported
	// identifiers are assumed to be used from outside the codebase.
	Public []string
	// BuildTags lists the build-tag sets to analyse. The default is one
	// set with no tags.
	BuildTags [][]string
	// GOOSARCH lists the platforms to analyse, as os/arch. The default is
	// the host platform.
	GOOSARCH []string
}

// A Finding is one declaration that can be deleted or unexported.
type Finding = report.Finding

// Kind is the category of a Finding.
type Kind = report.Kind

// The kinds of finding.
const (
	UnreachableFunc = report.UnreachableFunc
	UnusedType      = report.UnusedType
	UnusedConst     = report.UnusedConst
	UnusedVar       = report.UnusedVar
	UnusedField     = report.UnusedField
	CanUnexport     = report.CanUnexport
)

// Analyze loads the codebase described by cfg under every configured build
// variant and returns its findings, sorted by position. A declaration is
// reported only if it is dead in every variant.
//
// Analyze fails if any package does not load or type-check. It runs the go
// command but never uses the network.
func Analyze(ctx context.Context, cfg Config) ([]Finding, error) {
	dir := cfg.Dir
	if dir == "" {
		dir = "."
	}
	patterns := cfg.Patterns
	if len(patterns) == 0 {
		patterns = []string{"./..."}
	}

	variants, err := variants(cfg)
	if err != nil {
		return nil, err
	}
	layout, err := load.Discover(ctx, dir)
	if err != nil {
		return nil, err
	}

	g := newGraph()
	public := load.NewMatcher(layout.Root, cfg.Public)
	for _, v := range variants {
		for _, group := range layout.Groups {
			if err := ctx.Err(); err != nil {
				return nil, err
			}
			unit, err := layout.Load(ctx, group, v, cfg.Tests)
			if err != nil {
				return nil, err
			}
			analyzeUnit(g, layout, unit, public, cfg.Tests)
		}
	}
	fs := g.findings(load.NewMatcher(layout.Root, patterns))
	report.Sort(fs)
	return fs, nil
}

// variants returns the cross product of the configured tag sets and
// platforms.
func variants(cfg Config) ([]load.Variant, error) {
	tagSets := cfg.BuildTags
	if len(tagSets) == 0 {
		tagSets = [][]string{nil}
	}
	platforms := []load.Variant{{}}
	if len(cfg.GOOSARCH) > 0 {
		platforms = nil
		for _, p := range cfg.GOOSARCH {
			goos, goarch, err := load.ParsePlatform(p)
			if err != nil {
				return nil, fmt.Errorf("deadscan: %v", err)
			}
			platforms = append(platforms, load.Variant{GOOS: goos, GOARCH: goarch})
		}
	}
	var out []load.Variant
	for _, tags := range tagSets {
		for _, p := range platforms {
			p.Tags = tags
			out = append(out, p)
		}
	}
	return out, nil
}

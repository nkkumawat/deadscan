# deadscan

![deadscan: find dead code and over-exported identifiers across a whole Go codebase](assets/social-preview.png)

deadscan finds Go code that can be deleted or unexported, across a whole
codebase: one module, a `go.work` workspace, or a repository holding several
modules.

It is built to run in CI. Its rule is: **when unsure whether something is
used, do not report it.** The cost of that rule is missed dead code; both
sides are listed under [Known limitations](#known-limitations).

How it works is described in [DESIGN.md](DESIGN.md).

## Install

Requires Go 1.26 or newer.

```sh
go install github.com/nkkumawat/deadscan/cmd/deadscan@latest
```

From a checkout: `go install ./cmd/deadscan`.

deadscan runs the `go` command to load packages and never uses the network
(`GOPROXY=off`). Dependencies must already be in the module cache; run
`go mod download` in each module first.

## Usage

```
deadscan [flags] [packages]

  -C dir             analyse the codebase rooted at dir (default: current directory)
  --test             include test files; tests, benchmarks, fuzz tests and examples are roots
  --public pattern   repeatable; treat matching packages as public API
  --tags a,b         repeatable; one build-tag set per use
  --platform os/arch repeatable
  --format text|json|sarif
  --baseline file    ignore findings listed in this file
  --write-baseline   write current findings to the baseline file
  --kinds list       comma-separated finding kinds to report
```

```sh
deadscan                                   # an application: nothing outside uses its exports
deadscan --test                            # ... and code used only by tests is live
deadscan --test --public 'example.com/mylib/...'      # a library
deadscan --platform linux/amd64 --platform windows/amd64 --tags '' --tags integration
deadscan --kinds unreachable-func,unused-type ./internal/...
```

**Packages** are `go list` patterns (`./...`, `./internal/...`,
`example.com/m/pkg`) selecting what to *report on*; the default is `./...`.
Whatever the patterns, every package of every module in or under the
directory is loaded and analysed, because use can come from anywhere.

**Output** in text format is one line per finding, sorted by position:

```
file:line:col: kind: name (reason)
lib/lib.go:13:6: unreachable-func: example.com/ws/lib.Unused (unreachable from any root)
```

**Exit status:** 0 if there are no new findings, 1 if there are, 2 if the
analysis failed. A package that does not load or type-check is a failure,
not a partial result.

### Application mode and library mode

By default deadscan assumes an *application*: nothing outside the loaded
modules uses them, so an export nobody inside uses is dead.

For a library, name its public packages with `--public`. Every exported
function, method, type, constant, variable and field in those packages is
treated as used.

### Tests

Without `--test`, test files are not loaded: code used only by tests is
reported as dead, and an identifier used only by an external test package
(`package foo_test`) is reported as `can-unexport`. Use `--test` unless you
want exactly that.

### Build variants

Each `--tags` use adds one tag set and each `--platform` one platform; all
combinations are analysed. A declaration is reported only if it is dead in
every combination in which its file is built. A file built in none of them
is not analysed at all. Without these flags, one variant is analysed: no
tags, host platform.

### Several modules

- If the directory contains `go.work`, the workspace is analysed as one
  program.
- Every other `go.mod` below the directory (outside `vendor`, `testdata`,
  `node_modules`, and directories starting with `.` or `_`) is analysed as a
  module of its own. References between them are recognised whether they
  are wired with `replace` directives or resolve to another copy of the
  module (module cache or `vendor`).

### Baseline

To adopt deadscan on a codebase with existing findings:

```sh
deadscan --test --baseline .deadscan-baseline --write-baseline   # once; exits 0
deadscan --test --baseline .deadscan-baseline                    # in CI: only new findings fail
```

The baseline lists `kind name` pairs, so it survives code moving between
lines and files. Lines starting with `#` are comments.

### As a library

```go
findings, err := deadscan.Analyze(ctx, deadscan.Config{
	Dir:      ".",
	Tests:    true,
	Public:   []string{"example.com/mylib/..."},
	GOOSARCH: []string{"linux/amd64", "windows/amd64"},
})
```

Package `report` writes findings as text, JSON or SARIF 2.1.0 and reads and
writes baselines.

## Finding kinds

| Kind | Meaning |
|---|---|
| `unreachable-func` | A function or method that no root reaches. Roots are `main`, `init` functions and package-level initializers of every package, tests (with `--test`), and the exported API of `--public` packages. Reachability is computed by Rapid Type Analysis, so calls through interfaces and function values are followed. |
| `unused-type` | A package-level type that live code never refers to. |
| `unused-const` | A package-level constant that live code never refers to. |
| `unused-var` | A package-level variable that live code never refers to. Its initializer still runs; when the initializer calls a function the reason says so, because deleting the variable deletes that call. |
| `unused-field` | A named field of a package-level struct type that live code never refers to. Not reported when the struct type is itself unused. |
| `can-unexport` | An exported, live identifier that no other package refers to. Never reported in `package main` or in test files. |

"Live code" means code that is itself not dead: a type used only by an
unreachable function is reported too. The reason distinguishes
`never referenced` from `referenced only by dead code`.

All findings taken together can be deleted and the code still compiles. A
single finding may be referenced by another finding, so deleting it alone
may not.

## Suppressing a finding

Put `//deadscan:keep` in the declaration's doc comment or at the end of its
line. No space after the slashes; a reason may follow.

```go
//deadscan:keep called from the debugger
func dumpState() { ... }

var legacyFlag bool //deadscan:keep

type wireHeader struct { //deadscan:keep   (also keeps every field)
	magic uint32
	pad   [4]byte
}

//deadscan:keep
const (           // keeps every constant of the block
	opRead = 1
	opWrite = 2
)
```

A kept declaration counts as live, so whatever it uses is not reported
either.

Other ways: `--baseline` for findings you accept for now, `--kinds` to turn
categories off, and package patterns to limit where findings are reported.

## What is never reported

- Declarations in generated files (`// Code generated ... DO NOT EDIT.`).
- Methods a type needs to satisfy an interface it is converted or asserted
  to, or a type constraint it is used with, including marker methods.
- Exported methods of types converted to an interface in reachable code
  (they can be called by reflection).
- Struct fields with a tag; all fields of structs passed as `any`
  (to `encoding/json`, `fmt`, `database/sql`, templates, ...); exported
  fields of structs used as any other interface value; embedded fields.
- Anything named by `//go:linkname`, `//export` or `//go:wasmexport`;
  functions without a body; declarations referenced from the package's
  assembly files.
- Blank identifiers, and what compile-time assertions such as
  `var _ I = T{}` need.
- Constants in an `iota` block of which at least one constant is used.
- Empty `Lock`/`Unlock` method pairs (the `noCopy` idiom).

## Known limitations

### False positives (reported, but in use)

deadscan can only see use that is visible in the loaded Go source.

- **Code outside the loaded modules.** Other repositories, plugins, and
  anything that links against your code. Use `--public` for packages that
  have outside users.
- **Tests, without `--test`.** See [Tests](#tests).
- **Build variants not analysed.** A declaration used only under a tag set
  or platform you did not pass is reported if its own file is built in a
  variant you did pass.
- **Reflection by name.** `reflect.Value.MethodByName` or `FieldByName` on
  a type that is never converted to an interface.
- **Templates.** `text/template` and `html/template` reach methods and
  fields through reflection. Data passed to `Execute` is covered; a type
  reached only through a function in a `FuncMap` is not.
- **Layout-only fields.** Unexported padding or alignment fields, and
  fields read only through `unsafe`, cgo or memory-mapped structs.
- **Names in strings.** `go:generate` tools, linker flags (`-X pkg.name`),
  debuggers and scripts that refer to an identifier by name. For `-ldflags
  -X` variables in particular, mark the variable `//deadscan:keep`.
- **Functions reached only through an interface from a function that is
  itself reached only as a stored value.** Reachability through interfaces
  is traced from functions RTA reaches by calls; a function that is merely
  referenced (stored, never called on any path RTA sees) is kept, and its
  direct references are followed, but not its dynamic calls.
- **`can-unexport` on fields of structs that other packages rely on
  structurally**, for example by assigning to an identical anonymous struct
  type.

### False negatives (dead, but not reported)

- Anything in a generated file, and anything used only by generated code.
- Anything in a file that imports `"C"` (cgo-processed files reach the
  analysis as generated code).
- Write-only fields and variables: an assignment counts as a use.
- Fields of any struct passed as `any`, tagged fields, and exported fields
  of structs used as interface values.
- Exported methods of any type converted to an interface in reachable code,
  and every method whose name and signature happen to satisfy an interface
  its type is converted to.
- Functions referenced only as values that are never called.
- Unused constants in an `iota` block where another constant is used.
- Interface methods that nothing calls, unused parameters, local
  declarations, and fields of struct types declared anywhere other than a
  package-level `type T struct { ... }`.
- Packages whose `init` only registers things nothing uses: every `init`
  and every package-level initializer is a root, even in a package nothing
  imports.
- `can-unexport` for methods whose receiver type is converted to an
  interface, embedded, or used as a type argument, and for anything in
  `package main`.

### Cost

Every analysed variant loads and type-checks the whole program from
source, standard library included, and builds its SSA form. Modules that
are not in a workspace are loaded one at a time, each with its own
dependencies. Time and memory therefore scale with (modules outside a
workspace) × (tag sets) × (platforms).

## Out of scope

deadscan does not modify source files, does not analyse code outside the
loaded modules, and does not access the network.

## Development

```sh
go build ./... && go vet ./... && go test ./...
```

Fixtures live under `testdata/`, one small module per scenario. Expected
findings are marked in the source with `// want kind [kind...]` on the line
of the declaration; `TestFixtures` requires the findings to match exactly.
`TestSuppressionsAreLoadBearing` removes each suppression from a copy of
its fixture and requires the protected declarations to be reported.
`TestSelf` runs deadscan on this repository (with `--test`, and the root
and `report` packages as public API) and expects no findings.

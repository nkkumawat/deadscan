# deadscan design

deadscan reports Go declarations that can be deleted (dead) or unexported
(over-exported). The governing rule is: **when unsure whether something is
used, do not report it.** Every design choice below resolves doubt toward
silence.

## 1. Pipeline

```
Config
  └─ load      discover modules, load every package (syntax + types)
       └─ per unit (module group × build-tag set × GOOS/GOARCH):
            reach   SSA + static conversion facts + RTA
            refs    declarations and reference edges from type info
            rules   suppressions (keep), extra edges, can-unexport guards
  └─ merge all units into one graph, mark from roots
  └─ report    findings: sorted, deterministic
```

### 1.1 Units

A *unit* is one `packages.Load` call: one module group analysed under one
build configuration.

- **Module groups.** If `Dir` contains `go.work`, all workspace modules form
  one group (one program, so cross-module calls are seen by RTA). Every other
  `go.mod` found under `Dir` (skipping `vendor`, `testdata`, `node_modules`,
  and directories starting with `.` or `_`) is its own group. If `Dir` holds
  no `go.mod` at all but lies inside a module, that module is the group.
- **Build configurations.** The cross product of `BuildTags` (default: one
  empty set) and `GOOSARCH` (default: the host platform).

Every unit loads **all** packages of its modules (`./...`), never just the
requested patterns. `Config.Patterns` only selects which packages findings
are *reported* for. Evidence of use must come from the whole codebase;
loading less would produce false positives.

`go list` runs with `GOPROXY=off`, so the tool never touches the network.
Any package that fails to load or type-check is a hard error (exit 2):
incomplete type information cannot support a claim of deadness.

### 1.2 Identity across units

The same declaration is seen many times: in each build configuration, in the
plain and test variants of a package, and as a dependency of another module.
Each sighting has different `types.Object` pointers, so nodes are keyed by
**declaration position** (`file:line:col` of the declaring identifier, after
`//line` adjustment).

One case has no shared position: module A depends on a *copy* of local module
B (module cache or `vendor/`, no `replace`). Objects in such "shadow"
packages are keyed by **symbol name** (`pkgpath.Name`, `pkgpath.T.Method`,
`pkgpath.T.field`), and every local declaration gets an edge from its symbol
node to its position node.

### 1.3 The graph

Nodes are declarations: functions and methods, package-level types,
constants and variables, and fields of package-level struct types.

Edges `owner → target` come from `types.Info.Uses` and `Selections`: every
identifier inside a declaration that resolves to a node is an edge from the
enclosing declaration. Ownership:

| Syntax | Owner of the references inside |
|---|---|
| `func` declaration (receiver, signature, body) | the function |
| type declaration | the type; a named field's type expression is owned by the field |
| const spec (type and values) | each constant in the spec |
| var spec, type expression | each variable in the spec |
| var spec, initializer values | **root** (initializers always run) |
| `init`, `main.main`, blank-named declarations | **root** |

Additional uses recorded by `refs`:
- a selection through embedded fields uses every embedded field on the path;
- an unkeyed composite literal `T{1, 2}` uses every field of `T`;
- a struct-to-struct conversion uses every field of both types.

Any reference counts as a use, including a write. Write-only fields and
variables are therefore not reported (false negative, by choice).

### 1.4 Liveness

1. `reach` builds SSA for the whole program (`ssa.InstantiateGenerics`) and
   runs RTA from the root functions (section 2). Each reachable function is
   mapped to its source declaration (instantiations via `Origin`) and becomes
   a graph root.
2. Declarations kept by a suppression rule become roots too (section 3).
3. After all units are merged, one mark phase computes everything reachable
   from the roots. A declaration is live iff it is marked.

Consequences:

- **Variants.** Roots and edges are unioned over all units, so a declaration
  is reported only if it is dead in every configuration in which it was
  loaded. A file excluded from every configuration is never loaded and never
  reported.
- **Functions** are live if RTA reaches them *or* live code references them
  syntactically. The second clause covers references RTA does not treat as
  calls (a function value stored but never invoked): deleting such a function
  would not compile.
- **Transitivity.** A type used only by dead functions is itself dead.
- **Consistency.** Anything deadscan declines to report is treated as live
  and keeps what it references alive. Deleting *all* findings together
  therefore leaves code that compiles. Deleting a single finding may not, if
  another finding refers to it.

### 1.5 Findings

For each declaration in a package matched by `Patterns`, not kept:

- not live → `UnreachableFunc`, `UnusedType`, `UnusedConst`, `UnusedVar`, or
  `UnusedField`. A field is not reported when its struct type is itself dead
  (the type finding covers it).
- live, exported, never referenced from another package, and no guard applies
  (section 4) → `CanUnexport`.

The reason of a dead type, constant, variable or field says whether it is
"never referenced" or "referenced only by dead code". For an unused variable
whose initializer calls a function, the reason adds a warning: the
initializer runs today, and deleting the variable deletes the call.

## 2. Root set

| Root | Notes |
|---|---|
| `main` of every `package main` | |
| the synthesized `init` of **every** loaded local package | covers `init` functions and package-level initializers, even of packages nothing imports |
| `Test*`, `Benchmark*`, `Fuzz*`, `Example*`, `TestMain` in `_test.go` files | only when `Tests` is set; without it test files are not loaded |
| every exported func, method, type, const, var and field in packages matching `Public` | library mode |
| every function kept by a suppression rule | so their callees stay live |

Generic functions cannot be RTA roots (no single SSA body to analyse soundly);
when one is a root, its syntactic references keep its callees live instead.

## 3. Suppression rules

A suppressed declaration is never reported in any category and is treated as
live.

| # | Rule | Mechanism |
|---|---|---|
| S1 | Generated files | `ast.IsGenerated` (the standard `// Code generated ... DO NOT EDIT.` header before the package clause). Every declaration in the file is kept. cgo-processed files carry this header, so files that `import "C"` are covered here. |
| S2 | Interface satisfaction, incl. marker methods | From SSA: every `MakeInterface` gives a pair (concrete type `T`, interface `I`). Each method of `I` is resolved in `T`'s method set (through embedding) and the concrete method is kept. Additionally, for every `T` converted to *any* interface and every interface that is the target of a type assertion or type switch anywhere in the program, if `T` implements it the methods are kept. The scan covers all functions, reachable or not: unreachable code must still compile. Inside generic function bodies the types are written in terms of type parameters; there, matching method names are enough (the instantiations that meet at run time are unknown). |
| S3 | Constraint satisfaction | From `types.Info.Instances`: for each type argument and its constraint, the constraint's methods on the argument type are kept. |
| S4 | Reflection (exported methods) | RTA itself treats every exported method of a type converted to an interface in reachable code as reachable. |
| S5 | Struct tags | A field with a struct tag is kept. |
| S6 | Reflection (fields) | A value converted to an interface may reach `encoding/json`, `encoding/gob`, `fmt`, `database/sql`, `text/template`, `reflect`, etc. For a conversion to the **empty interface** (the parameter type of those APIs), all fields of every struct reachable through the type's structure (pointers, slices, arrays, maps, channels, nested structs, named types) are kept. For a conversion to **any other interface**, the exported fields of those structs are kept: the value may still be passed on to an encoder, which sees exported fields only. |
| S7 | Embedded fields | Never reported: they change method sets and promoted names. |
| S8 | `//go:linkname` | The local name is kept; if the directive names a target symbol in a loaded package, that is kept too. |
| S9 | `//export`, `//go:wasmexport` | The named function is kept. |
| S10 | No body | A function declared without a body (assembly, linkname) is kept. |
| S11 | Assembly references | For packages with `.s` files, every `·name` token keeps the package-level declaration `name`. If a `.s` file includes `go_asm.h`, all constants and struct fields of the package are kept. |
| S12 | `//deadscan:keep` | In the doc comment or on the same line of a declaration. On a `type`, also keeps its fields. On a grouped `const`/`var`/`type` block, keeps every member. |
| S13 | Blank identifiers | `_` is never a declaration; what it references is owned by root. `var _ I = T{}` therefore keeps `T` and (via S2) the methods `I` needs. |
| S14 | iota groups | In a parenthesised const block using `iota`, if one constant is live all are: deleting one renumbers the rest. |
| S15 | Lock/Unlock markers | A `Lock()`/`Unlock()` pair with no parameters or results is kept (the `noCopy` idiom read by `go vet`). |

## 4. Can-unexport guards

`CanUnexport` is not reported for:

- declarations in `package main` (nothing can import them), in `_test.go`
  files, in `Public` packages, or kept by any rule in section 3;
- identifiers referenced from another package. An external test package
  (`p_test`) is another package. A type also counts as referenced when
  another package uses a function, method, variable or field whose type
  mentions it;
- methods whose receiver type is converted to an interface anywhere, is
  embedded in any struct, is visible to reflection (S6), or is used as a type
  argument. In each case the exported name may be needed by an interface,
  a promoted selector, or reflection;
- fields of structs involved in a struct-to-struct conversion (field names
  are part of type identity).

## 5. Packages

| Package | Responsibility |
|---|---|
| `internal/load` | module discovery, `packages.Load`, local/shadow classification, pattern matching |
| `internal/reach` | SSA construction, conversion/assertion facts, RTA |
| `internal/refs` | declaration index and reference edges for one unit |
| `internal/rules` | suppression rules and can-unexport guards |
| `report` | `Finding`, `Kind`, text/JSON/SARIF writers, baseline |
| root | `Config`, `Analyze`: orchestration, merge, mark, findings |
| `cmd/deadscan` | flags, baseline, exit codes |

## 6. Known imprecision

False negatives (dead code not reported) are accepted wherever a rule above
is conservative; see the README for the list users need.

False positives remain possible when use is invisible to static analysis:
`reflect` method lookup by name on a type never converted to an interface,
references from code outside the loaded modules, references from other
build configurations than those analysed, and fields read only through
`unsafe` or cgo layouts.

RTA runs once per unit. A function that is live only by syntactic reference
(not RTA-reachable) does not have its *dynamic* callees traced. Its static
references are still followed, and S2 keeps methods needed for satisfaction,
so the residual risk is reporting a method that such a function could only
call through an interface.

## 7. Testing

- `testdata/` holds one small module per scenario. Expected findings are
  `// want kind...` comments on the declaring line; `TestFixtures` requires
  an exact match, so every declaration without a comment is also an
  assertion that it is *not* reported.
- Each suppression fixture contains both the suppressed declarations and a
  near-identical unsuppressed neighbour that must be reported.
- `TestSuppressionsAreLoadBearing` copies a fixture, removes the one thing a
  rule keys on (the directive, the tag, the header, the conversion, ...), and
  requires the previously silent declarations to be reported. This shows the
  rule, and not an accident of the fixture, is what suppresses them.
- `TestSelf` analyses this repository with `Tests` set and the root and
  `report` packages as `Public`, and expects no findings.

## Open issues

None blocking. Decisions that deviate from a literal reading of the brief:

- `CanUnexport` is not reported in `package main`. Every exported name there
  is "referenced only inside its package" by construction, and reporting them
  all would bury the useful findings.
- Files that `import "C"` are treated as generated (S1) because that is how
  `go/packages` presents them. Dead code in such files is not reported.
- `Patterns` filter what is reported; they do not limit what is loaded
  (section 1.1). Loading only the named packages would make everything
  used from elsewhere look dead.
- S6 goes beyond the brief ("fields of types passed to reflection-based
  APIs"): exported fields of structs converted to *any* interface are kept
  as well. Running on golang.org/x/tools showed why: analysis facts are
  passed as a non-empty interface and then gob-encoded.
- The CLI has one flag the brief does not list, `-C dir`.
- Not exercised by a fixture: a dependency copy resolved from the module
  cache (as opposed to `vendor/`, which is). Both take the same path
  through the code (section 1.2), but a module-cache fixture would need
  network access or a pre-populated cache.

---
name: pbt
description: |
  A skill that applies Property Based Testing (pgregory.net/rapid) to gqlgenc functions and pins down, as minimal counterexamples, the places where a property breaks on inputs that table-driven tests do not pick. For each counterexample it determines whether it can be reached from the user's schema, queries, or configuration, from a server response, or from user code that calls the client. It turns counterexamples into labeled unit tests ([バグの疑い]) and commits, as rapid tests, the properties copied from GoDoc Postconditions that produced no counterexample.
  Especially useful when:
  - You want to check name conversion, import management, writing generated files, building introspection, or client encoding and decoding for bugs at the boundaries
  - You want to find inputs that break the round trip of generated code (UnmarshalJSONFrom / MarshalJSONTo)
  - You want to confirm that an implementation returns the same results before and after a refactoring, or the same results as the gqlgen implementation it was copied from
allowed-tools: ["Bash", "Read", "Edit", "Write", "Glob", "Grep", "Agent", "Skill"]
---

# Property Based Testing (PBT) Guide

Apply PBT to gqlgenc functions, find counterexamples that break a property (a condition that should hold for any input), check whether user input can reach each counterexample, and then pin the counterexamples down as table-driven unit tests. The rapid PoC used for exploration is not committed. What is committed is unit tests whose inputs are the shrunk minimal counterexamples with expected values written as literals, and rapid tests of the properties copied from GoDoc Postconditions and Invariants that produced no counterexample.

## Principles

- **Go through the stages in order.** Finish stage 1 (single pure functions) completely before moving to stage 2 (combined processing and generated code). Report the results of each stage briefly when it is done, then move on.
- **Do not commit the exploration PoC.** The seed changes on every run, so a counterexample of an unfixed bug would suddenly appear in CI for unrelated changes (the test becomes flaky). Put `//go:build pbt` on PoC files and keep them untracked, so that they are excluded from the other tests and from lint. Delete them when the work is done, whether or not counterexamples were found.
- **Make the generator range the whole range that the current input validation lets through.** The range for each input follows the table in "Input Sources and Ranges". Narrowing the range to the implicit assumptions of the generated code (such as "names start with a letter") misses counterexamples.
- **Respect the function's GoDoc Preconditions.** Inputs that break a Precondition cause panics that show up as a flood of noise.
- **Write properties as relations, not as a reimplementation of the computation.** Examples are round trips (encoding then decoding gives back the original), idempotence (applying twice is the same as applying once), determinism (the same input gives the same output), agreement between two implementations, the shape of the output (it is a Go identifier, it parses, it is gofmt-formatted), and inclusion (only the imports that are used are written). Do not compute the expected value with the same formula as the code under test and compare.
- **Turn GoDoc Postconditions and Invariants into properties.** If the GoDoc of the target function has `Postcondition:` or `Invariant:`, map each item to one property and quote the item, without rewording it, in the property's comment. Apply these items before the other candidates.
- **Use agreement between two implementations.** For functions copied from gqlgen (`gosrc.ToGo` and gqlgen's `templates.ToGo`, for example) and for replaced implementations (formatting moved from `golang.org/x/tools/imports` to our own code, for example), make "gives the same result as the original implementation" a property. If the GoDoc says "gives the same result", treat it as a Postcondition.
- **Fix production code only when it breaks a GoDoc Postcondition or Invariant.** Split the work into a commit with a test that pins the violation as the current behavior, and a commit that fixes the implementation and the test's expected value. For counterexamples of properties not written in the GoDoc, do not fix production code; show them as `[バグの疑い]` cases and in an Issue draft. Do not create the Issue yourself.
- **Build and test only the target package and function, with `-run`.** Do not run them over the whole module.

## Overall Flow

| Phase | What to do | Output |
|---|---|---|
| 1. Survey | Read the target functions, list candidate properties, and split them into stages | List of candidates and table of stages (report only) |
| 2. Setup | Prepare the rapid dependency and the PoC files | Untracked PoC files |
| 3. Stage 1 | Apply properties to single pure functions | List of counterexamples |
| 4. Stage 2 | Apply properties to processing that chains several functions, and to generated code | List of counterexamples |
| 5. Reachability | Check in the code whether user input can reach each counterexample's input | Conclusion for each counterexample |
| 6. Tests | Turn counterexamples into labeled unit tests, and the Postcondition properties without counterexamples into rapid tests. Fix implementations that break a Postcondition | Test commits, implementation fix commits |
| 7. Issue draft | For counterexamples of properties not written in the GoDoc, show a draft centered on the problem visible to users | Draft (not created) |

## Phase 1: Survey

1. Read the target functions and check whether PBT is easy to apply. Pure functions that do not depend on files, the network, or go list are easy to apply it to. Functions that write files (such as `gosrc.WriteFile`) can be tested by writing to `t.TempDir()`.
2. Read the code and list candidate properties. Group them as follows, and tabulate them with the function name and `file:line`.
   - **Things that can panic**: places where a server response, the user's schema, or the user's Go values reach the code without passing validation (for example, null elements in an introspection response)
   - **Things that generate broken code**: names that are not Go identifiers, unused imports, output that does not parse, duplicate types with the same name
   - **Things whose values silently shift**: values change through an encode/decode round trip, output changes on every run, results differ from the original implementation
   - **GoDoc Postconditions and Invariants**: include every `Postcondition:` and `Invariant:` item in the GoDoc of the target function
3. Split the candidates into stages (1 and 2). Candidates that depend on a sequence of operations and failures along the way, such as backing up and committing output (`output_backup.go`), are targets for state machine tests; this skill does not handle them and only leaves them in the report.

| Stage | Targets | Example properties |
|---|---|---|
| 1 | Single pure functions (`gosrc.ToGo`, `gosrc.Imports`, `client.MergeJSONObject`, `truncateForMessage`, `introspection.NewQuery`) | The result is a Go identifier, matches the gqlgen implementation, aliases are unique per import path, the same input gives the same output |
| 2 | Chained processing and generated code (`gosrc.WriteFile`, introspection validation and building, building requests, `UnmarshalJSONFrom` / `MarshalJSONTo` of generated types) | No panic once validation passes, encoding then decoding gives back the original, the output is gofmt-formatted and parses |

4. Report the table of candidates and stages, then go to Phase 2.

## Input Sources and Ranges

The generator range and the Phase 5 reachability are decided by where the input comes from.

| Input | Source | Range |
|---|---|---|
| GraphQL names (types, fields, arguments, operations, fragments) | The user's schema and queries, the server's introspection response | All GraphQL Names (`[_A-Za-z][_0-9A-Za-z]*`). Also generate names that are only `_`, start with `_`, contain digits, or contain initialisms (ID, URL) |
| Structure of schemas and queries | The user's files | Everything that passes gqlparser validation. For inputs that do not pass, confirm that gqlparser rejects them and `t.Skip` |
| Introspection response | The server | Any JSON. Both responses that follow the spec and responses that do not (null elements, unknown kinds, references not in the type list) |
| Response body | The server | Any byte sequence. Both `{"data": …, "errors": […]}` that follows the spec and broken bodies |
| Go values of variables | User code that calls the client | Any value of the generated Vars type (`rapid.Make`). Also generate a `graphql.Upload` whose `File` is nil or whose `ContentType` contains a newline |
| Import paths and package names | The bound packages (`bind.type.packages`, `@goModel`) | Any path that is a valid Go module path. Also generate different paths with the same package name, paths containing `vendor/`, and paths ending in `/v2` |

## Phase 2: Setup

1. Check the rapid dependency (`grep -n rapid go.mod`). If it is missing, add it with `go get pgregory.net/rapid@latest`. Do not run `go mod tidy` while PoC files exist: `go mod tidy` also looks at the imports of files with build tags. If you do not commit a test that imports rapid, restore go.mod and go.sum at the end of the work.
2. Create the PoC file in the target package (for example `internal/gosrc/name_property_poc_test.go`, in the same package as the target). Write `//go:build pbt` at the top of the file so that it compiles only with `-tags pbt`. Name the test functions `TestPoC_<target>` to distinguish them from committed tests. Do not `git add` this file.

## Phase 3–4: Applying Properties

### Writing rapid

Write the property inside `rapid.Check`, and generate inputs with `rapid.StringMatching`, `rapid.SliceOfN`, `rapid.SampledFrom`, `rapid.Permutation`, `rapid.Bool`, `rapid.OneOf`, `rapid.Custom`, and `rapid.Make`. Build structs with plain code that assembles struct literals from the generated values. Do not introduce DSL-like helpers.

```go
// GoDoc of gosrc.ToGo: "The result is the same as gqlgen's templates.ToGo (it copies the same rules)."
rapid.Check(t, func(t *rapid.T) {
	// Generate all GraphQL Names, mixed with spellings of initialisms
	name := rapid.OneOf(
		rapid.StringMatching(`[_A-Za-z][_0-9A-Za-z]{0,12}`),
		rapid.Custom(func(t *rapid.T) string {
			parts := rapid.SliceOfN(rapid.SampledFrom([]string{"id", "ID", "Id", "url", "URLs", "user", "_", "2", "HTTP"}), 1, 5).Draw(t, "parts")
			return strings.Join(parts, "")
		}),
	).Draw(t, "name")

	if got, want := ToGo(name), templates.ToGo(name); got != want {
		t.Fatalf("ToGo(%q) = %q, gqlgen's templates.ToGo returns %q", name, got, want)
	}
})
```

### Put the input in the failure message

In the `t.Fatalf` message, print the input that broke the property with `%q` or `%v`. The `Draw` log of rapid alone makes assembled structs and sources hard to read.

### Lean toward the boundaries

rapid prefers short values, so it rarely draws specific shapes (names that start with `_` followed by digits, three or more imports with the same package name, and so on). Mix a generator for the whole range and a generator leaning toward the boundaries with `rapid.OneOf`. You may also write the boundary generator, found by reading the code, as a separate property. In the report, state explicitly that it is "a generator leaning toward the boundaries".

### Mix in out-of-spec values rarely

When you want to mix in out-of-spec values (null elements, unknown kinds) rarely, as in an introspection response, decide with a value in the middle of the range, such as `rapid.IntRange(0, 999).Draw(t, …) == 531`. rapid prefers to draw the edge value (0) and also shrinks toward 0, so deciding with `== 0` makes the value that should be "rare" appear in most trials, and validation stops almost every trial. Deciding with a middle value makes shrunk counterexamples lean toward in-spec values. When one trial draws the decision hundreds of times, make the probability small enough that trials with no out-of-spec value at all still remain (`rareDraw` in `introspection/validate_property_test.go`).

### Pass only inputs that passed validation

To check "no panic once validation passes", call in the PoC, in the same order, the validation that callers run before the target function (`validateIntrospection`, gqlparser's `LoadSchema`, and so on), and stop with `t.Skip` on inputs that return an error. When invalid trials reach 10 times `-rapid.checks`, rapid fails with `[rapid] only generated N valid tests from M total`. This is not a counterexample; it is a sign that the validation or the generator rejects too many inputs.

### Running and reading counterexamples

```bash
go test -tags pbt -v -timeout 30m -run 'TestPoC_<target>' ./<package> -rapid.checks=10000 -rapid.nofailfile > "$TMPDIR/pbt.log" 2>&1
```

| Flag | Purpose |
|---|---|
| `-rapid.checks=N` | Number of trials (default 100). Raise it to 1000–20000 for exploration |
| `-rapid.nofailfile` | Do not write reproduction files to `testdata/rapid/` on failure. Otherwise untracked files are left behind |
| `-rapid.seed=N` | Reproduce the same input with the seed that rapid printed on failure |

- For properties that passed, record N from `[rapid] OK, passed N tests`, printed with `-v`. If N is smaller than `-rapid.checks`, the run was cut off before the deadline, so extend `-timeout`.
- For properties with counterexamples, record k from `[rapid] failed after k tests` and the shrunk minimal input.
- Also report, as a table of property, number of trials, and result, the properties that produced no counterexample. For properties copied from a GoDoc Postcondition, quote the item in the table.

## Phase 5: Reachability

For each counterexample, check in the code which input in "Input Sources and Ranges" can reach it.

- All callers of the target function, and the paths from the `gqlgenc` command and the client's public API (`gonav callers`)
- Whether there is validation that stops the counterexample's input (gqlparser's schema and query validation, `config` validation, `validateIntrospection`, errors at generation time)
- Whether the counterexample's input can be written as a valid schema, query, or response. If it can, actually run `gqlgenc` with that schema and query, and check the generated code and the result of `go build`.

The conclusion is one of the following.

| Conclusion | Example |
|---|---|
| Can happen (reachable from the user's schema, queries, or configuration) | A field name that is valid in GraphQL turns into a name that is not a Go identifier |
| Can happen (reachable from a server response) | An out-of-spec introspection response causes a panic |
| Can happen (reachable from user code that calls the client) | Depending on the Vars value, the encoding produces a broken request |
| Cannot happen (no caller produces that input) | The package names passed to `Imports.Reserve` are only constants in the generator's code |
| Not reachable because of the function's GoDoc Precondition | A counterexample where the PoC passed a value breaking the Precondition directly |

Do not treat assumptions that are not written in the GoDoc as Preconditions. If every caller satisfies such an assumption, conclude "cannot happen" and propose adding it to the GoDoc as a Precondition.

## Phase 6: Tests

Add the counterexamples as cases to the target function's table-driven test. Follow UnitTest in the repository's CLAUDE.md for how to write them (one test function per target function, `fields`, `args`, `want`, `cmp.Diff(want, got)`, Japanese case names, `t.Parallel()`).

- Use the shrunk minimal counterexample as the input, and write the current behavior as the expected value literal.
- Make counterexamples that are not reachable because of a Precondition ordinary cases without a label, and prefix the case names of the other counterexamples with `[バグの疑い]` ("suspected bug"). If the correct behavior is obvious, append `（正しくは…）` ("correctly, …") to the end of the case name.
- In the comment of a labeled case, write `確認する点: …か` (what to check) and `起こり得るか: …` (whether it can happen: the Phase 5 conclusion and path).
- Change the expected value of each added case to a wrong value once, confirm that the test fails, then restore it.

### Turning Postcondition properties into rapid tests

Of the properties copied from GoDoc Postconditions and Invariants, and from GoDoc stating agreement between two implementations, move the ones that produce no counterexample on the current implementation from the PoC into `<target file name>_property_test.go` and commit them. Remove the build tag and name the test function `Test<target>_Property` (for example `TestToGo_Property`). Before committing, confirm that no counterexample appears with `-rapid.checks=10000`. Keep it small enough to finish within a few seconds at the CI default number of trials (100). Do not move properties labeled `[バグの疑い]` or properties not written in the GoDoc.

### Fixing implementations that break a Postcondition

1. Add the shrunk minimal input as a `[バグの疑い]` case whose expected value is what the current implementation returns, and commit it.
2. Fix the implementation, rewrite the expected value and the case name of the case from step 1 (remove the label and `（正しくは…）`), and commit. Do not change the input.
3. Confirm with `-rapid.checks=10000` that the PoC property no longer finds a counterexample, and commit the rapid test.

For fixes that change the generated code, include the diff of the generated files under `testdata/` in the same commit, and write it in the CHANGELOG.

## Phase 7: Issue Draft

For counterexamples of properties not written in the GoDoc, show a draft centered on the problem visible to users (generated code does not compile, a panic, a value silently changes). In the body, write the minimal schema, query, and response that reproduce it, the Phase 5 path, and the name of the corresponding unit test case. Do not create the GitHub Issue yourself; the user decides whether to create it.

## Cleanup

- Delete every PoC file you created (`command rm -f <package>/<name>_poc_test.go`).
- If you forgot `-rapid.nofailfile`, rapid writes failure files to `testdata/rapid/<test name>/` under the package. Delete them, and if a `testdata` directory that did not exist before is left empty, remove it with `rmdir`.
- Confirm with `git status --short` that no untracked `*_poc_test.go` or `testdata/rapid/` remains.
- If you did not commit a rapid test, restore go.mod and go.sum.

## Checklist

- [ ] Did you finish stage 1 before moving to stage 2, and report the results of each stage?
- [ ] Did you make the generator range the whole range in "Input Sources and Ranges"?
- [ ] Can the boundary shapes be drawn through `rapid.OneOf`?
- [ ] Did you write properties as relations, not as a reimplementation of the computation?
- [ ] Did you map each GoDoc Postcondition and Invariant item to a property, and report a result for each item (counterexample found, no counterexample, not run)?
- [ ] Did you avoid committing the PoC files (and pass `-rapid.nofailfile`)?
- [ ] For each counterexample, did you check in the code which input reaches it, and write `起こり得るか: …` in the comment of labeled cases?
- [ ] For counterexamples that can happen, did you actually run `gqlgenc` with that schema and query?
- [ ] Did you commit the Postcondition properties without counterexamples as rapid tests in `<target file name>_property_test.go`?
- [ ] Did you fix implementations that break a Postcondition in two commits: one pinning the violation with a test, and one fixing the implementation and the expected value?
- [ ] Did you show an Issue draft instead of creating the Issue yourself?

## References

- **How to write unit tests**: `CLAUDE.md` in the repository (UnitTest)
- **Architecture and how to read the code**: `README.md` "Architecture and Processing Flow" and "How to Read the Code"
- **rapid**: https://pkg.go.dev/pgregory.net/rapid

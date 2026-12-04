package main

import (
	"bytes"
	"errors"
	"fmt"
	"go/parser"
	"go/scanner"
	"go/token"
	"io/fs"
	"os"
	"slices"
	"strings"

	"github.com/Yamashou/gqlgenc/v3/config"
)

// maxPackageErrorsInMessage is the maximum number of errors from packages loaded by gqlgen included in the error
// reported when a generated file cannot be parsed. A package whose imports cannot be read returns one error per
// import, so only the first ones are included.
const maxPackageErrorsInMessage = 3

// validateOutputs checks that the configured output files (model, query, client) can be parsed as Go source.
//
// When gqlgen's templates.Render fails to format the output, it only writes "gofmt failed on ..." to standard
// error, writes the unformatted content as is, and returns no error. If a bound type cannot be resolved, unparsable
// code such as `*invalid type` is produced, so this function fails here and lets the caller restore the previous
// outputs. As a clue to the cause, package load errors, if any, are attached to the error.
//
// Precondition: the working directory is the base of the output files' relative paths.
func validateOutputs(cfg *config.Config, cache *packageCache) error {
	return validateUncheckedOutputs(cfg, cache, nil)
}

func validateUncheckedOutputs(cfg *config.Config, cache *packageCache, prevalidated map[string]bool) error {
	for _, output := range outputConfigs(cfg) {
		if prevalidated[output.Filename] {
			continue
		}
		if err := validateGoFile(output.Filename); err != nil {
			return fmt.Errorf("%w%s", err, packageLoadErrorsNote(cache))
		}
	}

	return nil
}

// validateGoFile returns an error if filename cannot be parsed as Go source.
// It returns nil when the file does not exist (a model file whose types were all excluded by the usage filter
// has been removed after generation).
func validateGoFile(filename string) error {
	src, err := os.ReadFile(filename)
	if err != nil {
		if errors.Is(err, fs.ErrNotExist) {
			return nil
		}

		return fmt.Errorf("read generated file: %w", err)
	}

	if _, err := parser.ParseFile(token.NewFileSet(), filename, src, parser.SkipObjectResolution); err != nil {
		return fmt.Errorf("generated file is not valid Go: %w%s", err, firstErrorLineNote(src, err))
	}

	return nil
}

// firstErrorLineNote returns the line at the first syntax error position as a note appended to the end of the
// error message. The caller removes the generated file and restores the previous output, so the user cannot check
// what was written at the position from the position alone. It returns an empty string when the line is blank or
// the position is unknown.
func firstErrorLineNote(src []byte, parseErr error) string {
	errs, ok := errors.AsType[scanner.ErrorList](parseErr)
	if !ok || len(errs) == 0 {
		return ""
	}

	lineNumber := 0
	for line := range bytes.Lines(src) {
		lineNumber++
		if lineNumber != errs[0].Pos.Line {
			continue
		}

		if text := bytes.TrimSpace(line); len(text) > 0 {
			return fmt.Sprintf("; line %d is: %s", lineNumber, text)
		}

		return ""
	}

	return ""
}

// packageLoadErrorsNote returns the load errors of the packages used for binding as a note appended to the end of
// an error message. It returns an empty string when there are no load errors.
//
// Unparsable code is usually generated when a bound type could not be resolved (e.g. golang.org/x/tools cannot
// read the export data written by the Go compiler, and the imported types become invalid type). It looks at both
// the packages loaded by our own binder (internal/typebind) and the packages loaded by gqlgen.
func packageLoadErrorsNote(cache *packageCache) string {
	var msgs []string

	if err := cache.binder.LoadErrors(); err != nil {
		msgs = append(msgs, err.Error())
	}

	if cache.gqlgen != nil && cache.gqlgen.Packages != nil {
		msgs = append(msgs, packageErrorMessages(cache.gqlgen.Packages.Errors())...)
	}

	if len(msgs) == 0 {
		return ""
	}

	return "; packages were loaded with errors: " + strings.Join(msgs, "; ")
}

// packageErrorMessages returns up to maxPackageErrorsInMessage messages of pkgErrs, deduplicated and sorted in
// ascending order. If more remain, it appends one entry giving their count.
//
// gqlgen returns the errors of loaded packages in map iteration order. Sorting makes the same state produce the
// same message.
func packageErrorMessages(pkgErrs []error) []string {
	msgs := make([]string, 0, len(pkgErrs))
	for _, pkgErr := range pkgErrs {
		msgs = append(msgs, pkgErr.Error())
	}

	slices.Sort(msgs)
	msgs = slices.Compact(msgs)

	if rest := len(msgs) - maxPackageErrorsInMessage; rest > 0 {
		msgs = append(msgs[:maxPackageErrorsInMessage], fmt.Sprintf("and %d more", rest))
	}

	return msgs
}

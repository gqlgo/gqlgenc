/*
Copyright (c) 2020 gqlgen authors

Permission is hereby granted, free of charge, to any person obtaining a copy
of this software and associated documentation files (the "Software"), to deal
in the Software without restriction, including without limitation the rights
to use, copy, modify, merge, publish, distribute, sublicense, and/or sell
copies of the Software, and to permit persons to whom the Software is
furnished to do so, subject to the following conditions:

The above copyright notice and this permission notice shall be included in all
copies or substantial portions of the Software.

THE SOFTWARE IS PROVIDED "AS IS", WITHOUT WARRANTY OF ANY KIND, EXPRESS OR
IMPLIED, INCLUDING BUT NOT LIMITED TO THE WARRANTIES OF MERCHANTABILITY,
FITNESS FOR A PARTICULAR PURPOSE AND NONINFRINGEMENT. IN NO EVENT SHALL THE
AUTHORS OR COPYRIGHT HOLDERS BE LIABLE FOR ANY CLAIM, DAMAGES OR OTHER
LIABILITY, WHETHER IN AN ACTION OF CONTRACT, TORT OR OTHERWISE, ARISING FROM,
OUT OF OR IN CONNECTION WITH THE SOFTWARE OR THE USE OR OTHER DEALINGS IN THE
SOFTWARE.
*/

// Package glob expands file path glob patterns, with support for "**" to match
// any number of intermediate directories.
package glob

import (
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
)

// Files expands the given glob patterns into a deduplicated list of matching
// file paths, preserving first-seen order. A "**" in a pattern overrides the
// default globbing and walks all subdirectories to match the remaining pattern.
func Files(patterns []string) ([]string, error) {
	seen := make(map[string]struct{})

	var files []string

	for _, pattern := range patterns {
		matches, err := expand(pattern)
		if err != nil {
			return nil, err
		}

		for _, match := range matches {
			if _, ok := seen[match]; ok {
				continue
			}

			seen[match] = struct{}{}
			files = append(files, match)
		}
	}

	return files, nil
}

func expand(pattern string) ([]string, error) {
	before, after, found := strings.Cut(pattern, "**")
	if !found {
		matches, err := filepath.Glob(pattern)
		if err != nil {
			return nil, fmt.Errorf("glob %q: %w", pattern, err)
		}

		return matches, nil
	}

	// Walk from the part before the first **, and match the path relative to that root against the pattern
	// after ** segment by segment. A ** segment matches zero or more directories, and every other segment
	// matches one path segment under filepath.Match rules (* is zero or more characters excluding the
	// separator, ? is one character). Translating to a regular expression would turn file-name characters
	// such as + ( ? into regex metacharacters and let * also match a prefix of a segment (super in superuser).
	root := before
	if root == "" {
		root = "."
	}

	patternSegments := append([]string{"**"}, splitSegments(after)...)
	for _, segment := range patternSegments {
		// filepath.Match returns ErrBadPattern for a malformed pattern regardless of the name being matched.
		if _, err := filepath.Match(segment, ""); err != nil {
			return nil, fmt.Errorf("glob %q: %w", pattern, err)
		}
	}

	var matches []string

	if err := filepath.Walk(root, func(path string, _ os.FileInfo, err error) error {
		if err != nil {
			return err
		}

		rel, err := filepath.Rel(root, path)
		if err != nil {
			return fmt.Errorf("relative path of %q: %w", path, err)
		}

		if matchSegments(patternSegments, splitSegments(rel)) {
			matches = append(matches, path)
		}

		return nil
	}); err != nil {
		return nil, fmt.Errorf("walk %q: %w", root, err)
	}

	return matches, nil
}

// splitSegments splits a path into segments. The separators are / and the OS separator; empty segments and "."
// are removed.
func splitSegments(path string) []string {
	segments := strings.FieldsFunc(filepath.ToSlash(path), func(r rune) bool { return r == '/' })

	return slices.DeleteFunc(segments, func(segment string) bool { return segment == "." })
}

// matchSegments reports whether the path segments name match the pattern segments pattern. A "**" in pattern
// matches zero or more segments, and every other segment is matched against one segment of name with
// filepath.Match.
//
// Precondition: every segment of pattern is a valid filepath.Match pattern.
func matchSegments(pattern, name []string) bool {
	if len(pattern) == 0 {
		return len(name) == 0
	}

	if pattern[0] == "**" {
		for i := 0; i <= len(name); i++ {
			if matchSegments(pattern[1:], name[i:]) {
				return true
			}
		}
		return false
	}

	if len(name) == 0 {
		return false
	}

	ok, _ := filepath.Match(pattern[0], name[0])

	return ok && matchSegments(pattern[1:], name[1:])
}

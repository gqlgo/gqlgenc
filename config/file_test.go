package config

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/google/go-cmp/cmp"
	"github.com/google/go-cmp/cmp/cmpopts"
)

func TestSchemaFilenames(t *testing.T) {
	t.Parallel()

	root := t.TempDir()
	// A file matching a glob with several **. The second ** spans several levels, bb/deep
	matchPath := filepath.Join(root, "aa", "mid", "bb", "deep", "schema.graphql")
	// A file that does not match because it does not contain the mid level
	noMatchPath := filepath.Join(root, "aa", "other", "schema.graphql")
	for _, p := range []string{matchPath, noMatchPath} {
		if err := os.MkdirAll(filepath.Dir(p), 0o750); err != nil {
			t.Fatalf("MkdirAll: %v", err)
		}
		if err := os.WriteFile(p, []byte("type Query { _: Boolean }"), 0o600); err != nil {
			t.Fatalf("WriteFile: %v", err)
		}
	}

	type args struct {
		schemaFilenameGlobs []string
	}

	type want struct {
		filenames []string
		err       error
	}

	tests := []struct {
		name string
		args args
		want want
	}{
		{
			// Even with several ** in the path, the first ** marks where the walk starts, and the remaining **
			// are treated as a pattern (* -> .+) that matches across several levels
			name: "with several ** in the path, the first ** marks the walk root and the rest match as a pattern",
			args: args{
				schemaFilenameGlobs: []string{filepath.Join(root, "**", "mid", "**", "schema.graphql")},
			},
			want: want{
				filenames: []string{matchPath},
			},
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			got, err := schemaFilenames(tt.args.schemaFilenameGlobs)

			if diff := cmp.Diff(tt.want.err, err, cmpopts.EquateErrors()); diff != "" {
				t.Errorf("error diff(-want +got): %s", diff)
			}
			if diff := cmp.Diff(tt.want.filenames, got, cmpopts.SortSlices(func(a, b string) bool { return a < b })); diff != "" {
				t.Errorf("filenames diff(-want +got): %s", diff)
			}
		})
	}
}

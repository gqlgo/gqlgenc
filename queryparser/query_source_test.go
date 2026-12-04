package queryparser

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/google/go-cmp/cmp"
	"github.com/google/go-cmp/cmp/cmpopts"
)

func TestLoadQuerySources(t *testing.T) {
	t.Parallel()

	root := t.TempDir()
	// A file matching a glob with several **. The second ** spans several levels, bb/deep
	matchPath := filepath.Join(root, "aa", "mid", "bb", "deep", "query.graphql")
	// A file that does not match because it does not contain the mid level
	noMatchPath := filepath.Join(root, "aa", "other", "query.graphql")
	for _, p := range []string{matchPath, noMatchPath} {
		if err := os.MkdirAll(filepath.Dir(p), 0o750); err != nil {
			t.Fatalf("MkdirAll: %v", err)
		}
		if err := os.WriteFile(p, []byte("query Q { __typename }"), 0o600); err != nil {
			t.Fatalf("WriteFile: %v", err)
		}
	}

	type args struct {
		queryFileNames []string
	}

	type want struct {
		names []string
		err   error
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
				queryFileNames: []string{filepath.Join(root, "**", "mid", "**", "query.graphql")},
			},
			want: want{
				names: []string{filepath.ToSlash(matchPath)},
			},
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			got, err := LoadQuerySources(tt.args.queryFileNames)

			if diff := cmp.Diff(tt.want.err, err, cmpopts.EquateErrors()); diff != "" {
				t.Errorf("error diff(-want +got): %s", diff)
			}

			gotNames := make([]string, 0, len(got))
			for _, src := range got {
				gotNames = append(gotNames, src.Name)
			}
			if diff := cmp.Diff(tt.want.names, gotNames, cmpopts.SortSlices(func(a, b string) bool { return a < b })); diff != "" {
				t.Errorf("names diff(-want +got): %s", diff)
			}
		})
	}
}

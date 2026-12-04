package glob

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/google/go-cmp/cmp"
	"github.com/google/go-cmp/cmp/cmpopts"
)

func TestFiles(t *testing.T) {
	t.Parallel()

	root := t.TempDir()
	// A file matching a glob with several **. The second ** spans several levels, bb/deep
	matchPath := filepath.Join(root, "aa", "mid", "bb", "deep", "schema.graphql")
	// A file that does not match because it does not contain the mid level
	noMatchPath := filepath.Join(root, "aa", "other", "schema.graphql")
	// Files used to match the pattern after **. They are placed directly under the root (** matching zero
	// directories), and with names containing regular expression metacharacters (+ ( ))
	userPath := filepath.Join(root, "users", "user.graphql")
	userAdminPath := filepath.Join(root, "users", "admin", "user_admin.graphql")
	superuserPath := filepath.Join(root, "users", "superuser.graphql")
	groupPath := filepath.Join(root, "routes", "(group).graphql")
	pagePath := filepath.Join(root, "routes", "blog", "+page.graphql")
	singleCharPath := filepath.Join(root, "routes", "a.graphql")
	for _, p := range []string{matchPath, noMatchPath, userPath, userAdminPath, superuserPath, groupPath, pagePath, singleCharPath} {
		if err := os.MkdirAll(filepath.Dir(p), 0o750); err != nil {
			t.Fatalf("MkdirAll: %v", err)
		}
		if err := os.WriteFile(p, []byte("type Query { _: Boolean }"), 0o600); err != nil {
			t.Fatalf("WriteFile: %v", err)
		}
	}

	type args struct {
		patterns []string
	}

	type want struct {
		files []string
		err   error
	}

	tests := []struct {
		name string
		args args
		want want
	}{
		{
			// Even with several ** in the path, the first ** marks where the walk starts, and the remaining **
			// match zero or more directories, across several levels
			name: "with several ** in the path, the first ** marks the walk root and the rest match as a pattern",
			args: args{
				patterns: []string{filepath.Join(root, "**", "mid", "**", "schema.graphql")},
			},
			want: want{
				files: []string{matchPath},
			},
		},
		{
			// Even if several patterns match the same file, duplicates are reduced to one
			name: "removes duplicates from the results of several patterns",
			args: args{
				patterns: []string{
					filepath.Join(root, "**", "schema.graphql"),
					filepath.Join(root, "aa", "mid", "bb", "deep", "schema.graphql"),
				},
			},
			want: want{
				files: []string{matchPath, noMatchPath},
			},
		},
		{
			// A pattern without ** is expanded with filepath.Glob
			name: "expands a pattern without ** with Glob",
			args: args{
				patterns: []string{filepath.Join(root, "aa", "other", "*.graphql")},
			},
			want: want{
				files: []string{noMatchPath},
			},
		},
		{
			// Returns empty when no file matches
			name: "returns empty when no file matches",
			args: args{
				patterns: []string{filepath.Join(root, "**", "nonexistent.graphql")},
			},
			want: want{
				files: nil,
			},
		},
		{
			// * after ** matches zero or more characters within an element. user*.graphql also matches
			// user.graphql, and does not match superuser.graphql, whose element does not start with user
			name: "* after ** also matches zero characters and does not match from the middle of an element",
			args: args{
				patterns: []string{filepath.Join(root, "users", "**", "user*.graphql")},
			},
			want: want{
				files: []string{userPath, userAdminPath},
			},
		},
		{
			// A file name after ** is matched against the whole element, so it does not match superuser.graphql
			name: "matches a file name after ** against the whole element",
			args: args{
				patterns: []string{filepath.Join(root, "users", "**", "user.graphql")},
			},
			want: want{
				files: []string{userPath},
			},
		},
		{
			// File names containing + ( ), which are regular expression metacharacters, are matched literally
			name: "+ and parentheses in a file name after ** match those characters",
			args: args{
				patterns: []string{
					filepath.Join(root, "routes", "**", "(group).graphql"),
					filepath.Join(root, "routes", "**", "+page.graphql"),
				},
			},
			want: want{
				files: []string{groupPath, pagePath},
			},
		},
		{
			// ? after ** matches one character
			name: "? after ** matches one character",
			args: args{
				patterns: []string{filepath.Join(root, "routes", "**", "?.graphql")},
			},
			want: want{
				files: []string{singleCharPath},
			},
		},
		{
			// An invalid pattern after ** (an unclosed [) is an error
			name: "an invalid pattern after ** is an error",
			args: args{
				patterns: []string{filepath.Join(root, "**", "[.graphql")},
			},
			want: want{
				err: filepath.ErrBadPattern,
			},
		},
		{
			// Walking from a nonexistent directory is an error
			name: "an error when the root directory does not exist",
			args: args{
				patterns: []string{filepath.Join("not_walkable", "**", "schema.graphql")},
			},
			want: want{
				err: cmpopts.AnyError,
			},
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			got, err := Files(tt.args.patterns)

			if diff := cmp.Diff(tt.want.err, err, cmpopts.EquateErrors()); diff != "" {
				t.Errorf("error diff(-want +got): %s", diff)
			}

			if diff := cmp.Diff(tt.want.files, got, cmpopts.SortSlices(func(a, b string) bool { return a < b })); diff != "" {
				t.Errorf("files diff(-want +got): %s", diff)
			}
		})
	}
}

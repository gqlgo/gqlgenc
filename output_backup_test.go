package main

import (
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/google/go-cmp/cmp"
	"github.com/google/go-cmp/cmp/cmpopts"
)

// previousModTime is the modification time the tests set on backup files. It is used to tell by modification
// time whether commit restored the previous file (rather than replacing it with the generated file).
var previousModTime = time.Date(2020, 1, 2, 3, 4, 5, 0, time.UTC)

// writeOutputFiles writes files to dir. Names ending with "/" create directories.
// Backup files (.gqlgenc.bak) get previousModTime.
func writeOutputFiles(t *testing.T, dir string, files map[string]string) {
	t.Helper()

	for name, content := range files {
		path := filepath.Join(dir, name)
		if strings.HasSuffix(name, "/") {
			if err := os.Mkdir(path, 0o750); err != nil {
				t.Fatalf("failed to create directory %s: %v", name, err)
			}
			continue
		}
		if err := os.WriteFile(path, []byte(content), 0o600); err != nil {
			t.Fatalf("failed to write %s: %v", name, err)
		}
		if strings.HasSuffix(name, outputBackupSuffix) {
			if err := os.Chtimes(path, previousModTime, previousModTime); err != nil {
				t.Fatalf("failed to set mod time of %s: %v", name, err)
			}
		}
	}
}

// readOutputFiles returns the names and contents of the files in dir. Directories get "/" appended to their names and empty content.
func readOutputFiles(t *testing.T, dir string) map[string]string {
	t.Helper()

	entries, err := os.ReadDir(dir)
	if err != nil {
		t.Fatalf("failed to read directory: %v", err)
	}

	files := make(map[string]string, len(entries))
	for _, entry := range entries {
		if entry.IsDir() {
			files[entry.Name()+"/"] = ""
			continue
		}
		content, err := os.ReadFile(filepath.Join(dir, entry.Name()))
		if err != nil {
			t.Fatalf("failed to read %s: %v", entry.Name(), err)
		}
		files[entry.Name()] = string(content)
	}

	return files
}

// previousKeptFiles returns, sorted by name, the names of the files in dir whose modification time is previousModTime.
func previousKeptFiles(t *testing.T, dir string) []string {
	t.Helper()

	entries, err := os.ReadDir(dir)
	if err != nil {
		t.Fatalf("failed to read directory: %v", err)
	}

	var names []string
	for _, entry := range entries {
		info, err := entry.Info()
		if err != nil {
			t.Fatalf("failed to stat %s: %v", entry.Name(), err)
		}
		if info.ModTime().Equal(previousModTime) {
			names = append(names, entry.Name())
		}
	}
	slices.Sort(names)

	return names
}

func TestBackupOutput(t *testing.T) {
	t.Parallel()

	type args struct {
		// files are the files in the output directory before the run
		files map[string]string
	}

	type want struct {
		backup *outputBackup
		files  map[string]string
		err    error
	}

	tests := []struct {
		name string
		args args
		want want
	}{
		{
			// The previous output is moved out of the output path and kept only in the backup file
			name: "moves the previous output to the backup file if there is one",
			args: args{
				files: map[string]string{"query_gen.go": "previous"},
			},
			want: want{
				backup: &outputBackup{state: outputBackupStatePreviousSaved},
				files:  map[string]string{"query_gen.go.gqlgenc.bak": "previous"},
			},
		},
		{
			// On the first generation there is nothing to back up, and it is not an error
			name: "backs up nothing when there is no previous output",
			args: args{
				files: map[string]string{},
			},
			want: want{
				backup: &outputBackup{state: outputBackupStateNoPrevious},
				files:  map[string]string{},
			},
		},
		{
			// The remaining backup file is the last successful output, and the file at the output path is the partial
			// output of an interrupted run. Overwriting the backup with it would lose the last successful output (gqlgo/gqlgenc#375)
			name: "keeps a leftover backup of an interrupted run as the previous output and deletes the partial output",
			args: args{
				files: map[string]string{
					"query_gen.go":             "partial",
					"query_gen.go.gqlgenc.bak": "last good",
				},
			},
			want: want{
				backup: &outputBackup{state: outputBackupStatePreviousSaved},
				files:  map[string]string{"query_gen.go.gqlgenc.bak": "last good"},
			},
		},
		{
			// When only the backup file remains (an interrupted run ended before writing output), it is also treated as the previous output
			name: "keeps a leftover backup as the previous output when only the backup remains",
			args: args{
				files: map[string]string{"query_gen.go.gqlgenc.bak": "last good"},
			},
			want: want{
				backup: &outputBackup{state: outputBackupStatePreviousSaved},
				files:  map[string]string{"query_gen.go.gqlgenc.bak": "last good"},
			},
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			dir := t.TempDir()
			writeOutputFiles(t, dir, tt.args.files)

			got, err := backupOutput(filepath.Join(dir, "query_gen.go"))

			if diff := cmp.Diff(tt.want.err, err, cmpopts.EquateErrors()); diff != "" {
				t.Errorf("error diff(-want +got): %s", diff)
			}

			// path and bakPath are under a temporary directory and differ per test, so they are excluded from the comparison
			if diff := cmp.Diff(tt.want.backup, got, cmp.AllowUnexported(outputBackup{}), cmpopts.IgnoreFields(outputBackup{}, "path", "bakPath")); diff != "" {
				t.Errorf("backup diff(-want +got): %s", diff)
			}

			if diff := cmp.Diff(tt.want.files, readOutputFiles(t, dir)); diff != "" {
				t.Errorf("files diff(-want +got): %s", diff)
			}
		})
	}
}

func TestOutputBackup_restore(t *testing.T) {
	t.Parallel()

	type fields struct {
		state outputBackupState
	}

	type args struct {
		// files are the files in the output directory before the run
		files map[string]string
	}

	type want struct {
		state outputBackupState
		files map[string]string
		err   error
	}

	tests := []struct {
		name   string
		fields fields
		args   args
		want   want
	}{
		{
			// A file partially written by the generation is replaced with the previous output
			name: "replaces a partial output with the previous output when it was backed up",
			fields: fields{
				state: outputBackupStatePreviousSaved,
			},
			args: args{
				files: map[string]string{
					"query_gen.go":             "partial",
					"query_gen.go.gqlgenc.bak": "previous",
				},
			},
			want: want{
				state: outputBackupStateRestored,
				files: map[string]string{"query_gen.go": "previous"},
			},
		},
		{
			// The previous output is also restored when the generation failed before writing output
			name: "restores the previous output when it was backed up and no output was written",
			fields: fields{
				state: outputBackupStatePreviousSaved,
			},
			args: args{
				files: map[string]string{"query_gen.go.gqlgenc.bak": "previous"},
			},
			want: want{
				state: outputBackupStateRestored,
				files: map[string]string{"query_gen.go": "previous"},
			},
		},
		{
			// No partial output of a failed generation is left at an output path that had no previous output
			name: "deletes the partial output when there was no previous output",
			fields: fields{
				state: outputBackupStateNoPrevious,
			},
			args: args{
				files: map[string]string{"query_gen.go": "partial"},
			},
			want: want{
				state: outputBackupStateRestored,
				files: map[string]string{},
			},
		},
		{
			// A later restore must not delete an output adopted after a successful generation
			name: "does nothing to an adopted output",
			fields: fields{
				state: outputBackupStateCommitted,
			},
			args: args{
				files: map[string]string{"query_gen.go": "generated"},
			},
			want: want{
				state: outputBackupStateCommitted,
				files: map[string]string{"query_gen.go": "generated"},
			},
		},
		{
			// A second restore on an already restored output does not delete the restored output
			name: "does nothing to an already restored output",
			fields: fields{
				state: outputBackupStateRestored,
			},
			args: args{
				files: map[string]string{"query_gen.go": "previous"},
			},
			want: want{
				state: outputBackupStateRestored,
				files: map[string]string{"query_gen.go": "previous"},
			},
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			dir := t.TempDir()
			writeOutputFiles(t, dir, tt.args.files)

			path := filepath.Join(dir, "query_gen.go")
			backup := &outputBackup{path: path, bakPath: path + outputBackupSuffix, state: tt.fields.state}

			err := backup.restore()

			if diff := cmp.Diff(tt.want.err, err, cmpopts.EquateErrors()); diff != "" {
				t.Errorf("error diff(-want +got): %s", diff)
			}

			if diff := cmp.Diff(tt.want.state, backup.state); diff != "" {
				t.Errorf("state diff(-want +got): %s", diff)
			}

			if diff := cmp.Diff(tt.want.files, readOutputFiles(t, dir)); diff != "" {
				t.Errorf("files diff(-want +got): %s", diff)
			}
		})
	}
}

func TestCommitOutputBackups(t *testing.T) {
	t.Parallel()

	type args struct {
		// files are the files in the output directory when generation has finished
		files map[string]string
		// states are the backup states of query_gen.go and client_gen.go, in that order
		states []outputBackupState
	}

	type want struct {
		states []outputBackupState
		files  map[string]string
		// previousKept are the names whose previous file (with the previous modification time) remains
		previousKept []string
		err          error
	}

	tests := []struct {
		name string
		args args
		want want
	}{
		{
			// Rewriting an output whose content is unchanged would change only its modification time and rerun downstream builds
			name: "restores the previous file and keeps the modification time when the generated content is unchanged",
			args: args{
				files: map[string]string{
					"query_gen.go":              "same",
					"query_gen.go.gqlgenc.bak":  "same",
					"client_gen.go":             "same",
					"client_gen.go.gqlgenc.bak": "same",
				},
				states: []outputBackupState{outputBackupStatePreviousSaved, outputBackupStatePreviousSaved},
			},
			want: want{
				states:       []outputBackupState{outputBackupStateCommitted, outputBackupStateCommitted},
				files:        map[string]string{"query_gen.go": "same", "client_gen.go": "same"},
				previousKept: []string{"client_gen.go", "query_gen.go"},
			},
		},
		{
			// Only outputs whose content changed use the generated file; unchanged outputs keep the previous file
			name: "keeps the generated file and deletes the backup when the generated content changed",
			args: args{
				files: map[string]string{
					"query_gen.go":              "generated",
					"query_gen.go.gqlgenc.bak":  "previous",
					"client_gen.go":             "same",
					"client_gen.go.gqlgenc.bak": "same",
				},
				states: []outputBackupState{outputBackupStatePreviousSaved, outputBackupStatePreviousSaved},
			},
			want: want{
				states:       []outputBackupState{outputBackupStateCommitted, outputBackupStateCommitted},
				files:        map[string]string{"query_gen.go": "generated", "client_gen.go": "same"},
				previousKept: []string{"client_gen.go"},
			},
		},
		{
			// When there is no output this time, such as after deleting a model file without declarations, the previous output must not be kept
			name: "deletes the backup when the generation left no file at the output path",
			args: args{
				files: map[string]string{
					"query_gen.go.gqlgenc.bak": "previous",
					"client_gen.go":            "generated",
				},
				states: []outputBackupState{outputBackupStatePreviousSaved, outputBackupStateNoPrevious},
			},
			want: want{
				states: []outputBackupState{outputBackupStateCommitted, outputBackupStateCommitted},
				files:  map[string]string{"client_gen.go": "generated"},
			},
		},
		{
			// Adopting the first and then failing on the second would make the first's previous output unrecoverable (gqlgo/gqlgenc#376).
			// The second output path is made a directory to reproduce an unreadable output
			name: "adopts no output and changes no file when an output cannot be read",
			args: args{
				files: map[string]string{
					"query_gen.go":              "generated",
					"query_gen.go.gqlgenc.bak":  "previous",
					"client_gen.go/":            "",
					"client_gen.go.gqlgenc.bak": "previous",
				},
				states: []outputBackupState{outputBackupStatePreviousSaved, outputBackupStatePreviousSaved},
			},
			want: want{
				states: []outputBackupState{outputBackupStatePreviousSaved, outputBackupStatePreviousSaved},
				files: map[string]string{
					"query_gen.go":              "generated",
					"query_gen.go.gqlgenc.bak":  "previous",
					"client_gen.go/":            "",
					"client_gen.go.gqlgenc.bak": "previous",
				},
				previousKept: []string{"client_gen.go.gqlgenc.bak", "query_gen.go.gqlgenc.bak"},
				err:          cmpopts.AnyError,
			},
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			dir := t.TempDir()
			writeOutputFiles(t, dir, tt.args.files)

			backups := make([]*outputBackup, 0, len(tt.args.states))
			for i, name := range []string{"query_gen.go", "client_gen.go"} {
				path := filepath.Join(dir, name)
				backups = append(backups, &outputBackup{path: path, bakPath: path + outputBackupSuffix, state: tt.args.states[i]})
			}

			err := commitOutputBackups(backups)

			if diff := cmp.Diff(tt.want.err, err, cmpopts.EquateErrors()); diff != "" {
				t.Errorf("error diff(-want +got): %s", diff)
			}

			gotStates := make([]outputBackupState, 0, len(backups))
			for _, backup := range backups {
				gotStates = append(gotStates, backup.state)
			}
			if diff := cmp.Diff(tt.want.states, gotStates); diff != "" {
				t.Errorf("states diff(-want +got): %s", diff)
			}

			if diff := cmp.Diff(tt.want.files, readOutputFiles(t, dir)); diff != "" {
				t.Errorf("files diff(-want +got): %s", diff)
			}

			if diff := cmp.Diff(tt.want.previousKept, previousKeptFiles(t, dir), cmpopts.EquateEmpty()); diff != "" {
				t.Errorf("previousKept diff(-want +got): %s", diff)
			}
		})
	}
}

func TestIsPackageClauseOnly(t *testing.T) {
	t.Parallel()

	type args struct {
		// content is the content of the file to check. If nil, no file is created
		content *string
	}

	type want struct {
		packageClauseOnly bool
	}

	content := func(s string) *string { return &s }

	tests := []struct {
		name string
		args args
		want want
	}{
		{
			// The shape of the file gqlgen's modelgen writes when the usage filter removes every type
			name: "true for a file with only a package clause and comments",
			args: args{
				content: content("// Code generated by github.com/99designs/gqlgen, DO NOT EDIT.\n\npackage gen\n"),
			},
			want: want{
				packageClauseOnly: true,
			},
		},
		{
			// Must not be deleted if there is even one type
			name: "false for a file with declarations",
			args: args{
				content: content("package gen\n\ntype Status string\n"),
			},
			want: want{
				packageClauseOnly: false,
			},
		},
		{
			// Imports also count as declarations (a file with only imports is not treated as empty and deleted)
			name: "false for a file with only imports",
			args: args{
				content: content("package gen\n\nimport _ \"fmt\"\n"),
			},
			want: want{
				packageClauseOnly: false,
			},
		},
		{
			// A file that cannot be read as Go may not be generated, so it is not a deletion target
			name: "false for a file that cannot be read as Go",
			args: args{
				content: content("not a go file"),
			},
			want: want{
				packageClauseOnly: false,
			},
		},
		{
			// When there is no file, such as when no model was generated, it returns false instead of an error
			name: "false when there is no file",
			args: args{
				content: nil,
			},
			want: want{
				packageClauseOnly: false,
			},
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			filename := filepath.Join(t.TempDir(), "model_gen.go")
			if tt.args.content != nil {
				if err := os.WriteFile(filename, []byte(*tt.args.content), 0o600); err != nil {
					t.Fatalf("failed to write file: %v", err)
				}
			}

			got := isPackageClauseOnly(filename)

			if diff := cmp.Diff(tt.want.packageClauseOnly, got); diff != "" {
				t.Errorf("diff(-want +got): %s", diff)
			}
		})
	}
}

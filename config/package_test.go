package config

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/google/go-cmp/cmp"
	"github.com/google/go-cmp/cmp/cmpopts"

	gqlgenconfig "github.com/99designs/gqlgen/codegen/config"
)

// writeFiles writes files (path relative to root → content) under root.
func writeFiles(t *testing.T, root string, files map[string]string) {
	t.Helper()

	for name, content := range files {
		path := filepath.Join(root, name)
		if err := os.MkdirAll(filepath.Dir(path), 0o750); err != nil {
			t.Fatalf("failed to create directory for %s: %v", name, err)
		}
		if err := os.WriteFile(path, []byte(content), 0o600); err != nil {
			t.Fatalf("failed to write %s: %v", name, err)
		}
	}
}

func TestNewPackageConfig(t *testing.T) {
	t.Parallel()

	type fields struct {
		// files are the files placed in each test's temporary directory (relative path → content)
		files map[string]string
	}

	type args struct {
		// filename is a path relative to the temporary directory. If empty, it is passed as empty
		filename string
	}

	type want struct {
		// The config's Filename is written as a path relative to the temporary directory
		config PackageConfig
		err    error
	}

	tests := []struct {
		name   string
		fields fields
		args   args
		want   want
	}{
		{
			name: "decides the package name and import path of the output directory",
			fields: fields{
				files: map[string]string{
					"go.mod":           "module example.com/shop\n",
					"domain/status.go": "package domain\n",
				},
			},
			args: args{
				filename: "domain/query_gen.go",
			},
			want: want{
				config: PackageConfig{
					Filename:   "domain/query_gen.go",
					Package:    "domain",
					ImportPath: "example.com/shop/domain",
				},
			},
		},
		{
			// On the first generation, the output directory does not exist yet
			name: "uses the directory name as the package name when the output directory does not exist",
			fields: fields{
				files: map[string]string{
					"go.mod": "module example.com/shop\n",
				},
			},
			args: args{
				filename: "gen/client_gen.go",
			},
			want: want{
				config: PackageConfig{
					Filename:   "gen/client_gen.go",
					Package:    "gen",
					ImportPath: "example.com/shop/gen",
				},
			},
		},
		{
			// Boundary: an output with generate.model.file or the like omitted
			name: "returns an output that is not generated when the file name is empty",
			args: args{
				filename: "",
			},
			want: want{
				config: PackageConfig{},
			},
		},
		{
			name: "an error when it is not a Go file",
			args: args{
				filename: "gen/query_gen.txt",
			},
			want: want{
				err: cmpopts.AnyError,
			},
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			root := t.TempDir()
			writeFiles(t, root, tt.fields.files)

			filename := tt.args.filename
			wantConfig := tt.want.config
			if filename != "" {
				filename = filepath.Join(root, filename)
			}
			if wantConfig.Filename != "" {
				wantConfig.Filename = filepath.ToSlash(filepath.Join(root, wantConfig.Filename))
			}

			got, err := newPackageConfig(filename)

			if diff := cmp.Diff(tt.want.err, err, cmpopts.EquateErrors()); diff != "" {
				t.Errorf("error diff(-want +got): %s", diff)
			}

			if diff := cmp.Diff(wantConfig, got); diff != "" {
				t.Errorf("config diff(-want +got): %s", diff)
			}
		})
	}
}

func TestPackageNameForDir(t *testing.T) {
	t.Parallel()

	type fields struct {
		// files are the files placed in each test's temporary directory (relative path → content)
		files map[string]string
	}

	type args struct {
		// dir is a path relative to the temporary directory
		dir string
	}

	type want struct {
		packageName string
	}

	tests := []struct {
		name   string
		fields fields
		args   args
		want   want
	}{
		{
			name: "returns the name in the package clause of a Go file",
			fields: fields{
				files: map[string]string{"domain/status.go": "package model\n"},
			},
			args: args{dir: "domain"},
			want: want{packageName: "model"},
		},
		{
			name: "returns the name of the first file in name order when there are several files",
			fields: fields{
				files: map[string]string{
					"domain/a.go": "package first\n",
					"domain/b.go": "package second\n",
				},
			},
			args: args{dir: "domain"},
			want: want{packageName: "first"},
		},
		{
			name: "skips files whose package clause cannot be read",
			fields: fields{
				files: map[string]string{
					"domain/a.go": "this is not Go source\n",
					"domain/b.go": "package second\n",
				},
			},
			args: args{dir: "domain"},
			want: want{packageName: "second"},
		},
		{
			name: "does not read non-Go files",
			fields: fields{
				files: map[string]string{"domain/README.md": "package readme\n"},
			},
			args: args{dir: "domain"},
			want: want{packageName: "domain"},
		},
		{
			// Boundary: on the first generation, the output directory does not exist yet
			name: "returns the directory name when the directory does not exist",
			args: args{dir: "gen"},
			want: want{packageName: "gen"},
		},
		{
			name: "replaces characters of the directory name not allowed in a package name with _",
			fields: fields{
				files: map[string]string{"my-app.v2/README.md": ""},
			},
			args: args{dir: "my-app.v2"},
			want: want{packageName: "my_app_v2"},
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			root := t.TempDir()
			writeFiles(t, root, tt.fields.files)
			dir := filepath.Join(root, tt.args.dir)

			got := packageNameForDir(dir)

			if diff := cmp.Diff(tt.want.packageName, got); diff != "" {
				t.Errorf("packageName diff(-want +got): %s", diff)
			}

			// Models are generated by gqlgen's modelgen, so the name must be the same as gqlgen's
			gqlgenOutput := gqlgenconfig.PackageConfig{Filename: filepath.Join(dir, "model_gen.go")}
			if err := gqlgenOutput.Check(); err != nil {
				t.Fatalf("gqlgen's PackageConfig.Check: %v", err)
			}
			if diff := cmp.Diff(gqlgenOutput.Package, got); diff != "" {
				t.Errorf("diff with gqlgen's package name (-want +got): %s", diff)
			}
		})
	}
}

// gqlgen's import path resolution writes to a cache in an unsynchronized package variable, so this test,
// which compares with gqlgen, does not run in parallel.
func TestImportPathForDir(t *testing.T) {
	type fields struct {
		// files are the files placed in each test's temporary directory (relative path → content)
		files map[string]string
	}

	type args struct {
		// dir is a path relative to the temporary directory
		dir string
	}

	type want struct {
		importPath string
	}

	tests := []struct {
		name   string
		fields fields
		args   args
		want   want
	}{
		{
			name: "returns the module path for the directory with go.mod",
			fields: fields{
				files: map[string]string{"go.mod": "module example.com/shop\n"},
			},
			args: args{dir: "."},
			want: want{importPath: "example.com/shop"},
		},
		{
			name: "adds the relative path to the module path for a directory below go.mod",
			fields: fields{
				files: map[string]string{
					"go.mod":                 "module example.com/shop\n",
					"domain/model/status.go": "package model\n",
				},
			},
			args: args{dir: "domain/model"},
			want: want{importPath: "example.com/shop/domain/model"},
		},
		{
			// On the first generation, the output directory does not exist yet
			name: "decides a directory that does not exist yet from the parent go.mod",
			fields: fields{
				files: map[string]string{"go.mod": "module example.com/shop\n"},
			},
			args: args{dir: "gen"},
			want: want{importPath: "example.com/shop/gen"},
		},
		{
			name: "decides from the nearest go.mod when go.mod files are nested",
			fields: fields{
				files: map[string]string{
					"go.mod":       "module example.com/shop\n",
					"tools/go.mod": "module example.com/tools\n",
				},
			},
			args: args{dir: "tools/cmd"},
			want: want{importPath: "example.com/tools/cmd"},
		},
		{
			name: "skips comments at the top of go.mod",
			fields: fields{
				files: map[string]string{"go.mod": "// module example.com/comment\n\nmodule example.com/shop\n\ngo 1.27\n"},
			},
			args: args{dir: "domain"},
			want: want{importPath: "example.com/shop/domain"},
		},
		{
			// Boundary: the temporary directory is in no module and not in GOPATH
			name: "returns an empty string without go.mod or GOPATH",
			args: args{dir: "gen"},
			want: want{importPath: ""},
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			// gqlgen's import path resolution cannot be called in parallel, so t.Parallel() is not called
			root := t.TempDir()
			writeFiles(t, root, tt.fields.files)
			dir := filepath.Join(root, tt.args.dir)

			got := importPathForDir(dir)

			if diff := cmp.Diff(tt.want.importPath, got); diff != "" {
				t.Errorf("importPath diff(-want +got): %s", diff)
			}

			// Models are generated by gqlgen's modelgen, so the import path must be the same as gqlgen's
			gqlgenOutput := gqlgenconfig.PackageConfig{Filename: filepath.Join(dir, "model_gen.go")}
			if diff := cmp.Diff(gqlgenOutput.ImportPath(), got); diff != "" {
				t.Errorf("diff with gqlgen's import path (-want +got): %s", diff)
			}
		})
	}
}

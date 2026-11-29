package main

import (
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/google/go-cmp/cmp"

	"github.com/Yamashou/gqlgenc/v3/config"
	"github.com/Yamashou/gqlgenc/v3/internal/cmputil"
	"github.com/Yamashou/gqlgenc/v3/internal/typebind"
)

// unloadablePackage is a bound package that fails to load because every file is excluded by build constraints.
const unloadablePackage = "github.com/Yamashou/gqlgenc/v3/testdata/integration/bind-unloadable-package/domain"

// maskTestDirs returns an error with the output's temporary directory in err's message replaced by <dir> and
// the repository root replaced by <repo>. It is used to keep paths that vary by environment out of expected values.
func maskTestDirs(t *testing.T, err error, dir string) error {
	t.Helper()

	if err == nil {
		return nil
	}

	repo, wdErr := os.Getwd()
	if wdErr != nil {
		t.Fatalf("failed to get working directory: %v", wdErr)
	}

	return errors.New(strings.NewReplacer(dir, "<dir>", repo, "<repo>").Replace(err.Error()))
}

func TestValidateOutputs(t *testing.T) {
	t.Parallel()

	type args struct {
		// files are the files in the output directory when generation has finished
		files map[string]string
		// model, query and client are the file names of the outputs defined in the configuration. If empty, the output is not defined
		model  string
		query  string
		client string
		// bindPackages are the import paths of the packages loaded as bound packages
		bindPackages []string
	}

	type want struct {
		err error
	}

	tests := []struct {
		name string
		args args
		want want
	}{
		{
			name: "returns nil when every output can be read as Go",
			args: args{
				files: map[string]string{
					"model_gen.go":  "package domain\n\ntype Order struct{}\n",
					"query_gen.go":  "package domain\n\ntype GetOrder struct{}\n",
					"client_gen.go": "package query\n",
				},
				model:  "model_gen.go",
				query:  "query_gen.go",
				client: "client_gen.go",
			},
			want: want{
				err: nil,
			},
		},
		{
			// Boundary: no outputs are defined
			name: "does not check outputs that are not defined",
			args: args{
				files: map[string]string{
					"model_gen.go": "package domain\n\ntype OrderFilter struct {\n\tCreatedAfter *invalid type\n}\n",
				},
			},
			want: want{
				err: nil,
			},
		},
		{
			// A model file from which the usage filter removed every type has been deleted after generation
			name: "does not check outputs whose file does not exist",
			args: args{
				files: map[string]string{
					"query_gen.go":  "package domain\n",
					"client_gen.go": "package query\n",
				},
				model:  "model_gen.go",
				query:  "query_gen.go",
				client: "client_gen.go",
			},
			want: want{
				err: nil,
			},
		},
		{
			// When a bound type cannot be resolved, gqlgen outputs code with invalid type written where the type goes
			name: "returns the position and line of the first syntax error for an unreadable model",
			args: args{
				files: map[string]string{
					"model_gen.go": "package domain\n\ntype OrderFilter struct {\n\tCreatedAfter graphql.Omittable[*invalid type] `json:\"createdAfter\"`\n}\n",
					"query_gen.go": "package domain\n",
				},
				model: "model_gen.go",
				query: "query_gen.go",
			},
			want: want{
				err: errors.New("generated file is not valid Go: <dir>/model_gen.go:4:42: missing ',' in type argument list; line 4 is: CreatedAfter graphql.Omittable[*invalid type] `json:\"createdAfter\"`"),
			},
		},
		{
			name: "returns the client's error when model and query can be read but client cannot",
			args: args{
				files: map[string]string{
					"model_gen.go":  "package domain\n",
					"query_gen.go":  "package domain\n",
					"client_gen.go": "package query\n\nfunc GetOrder() (*invalid type, error) {\n\treturn nil, nil\n}\n",
				},
				model:  "model_gen.go",
				query:  "query_gen.go",
				client: "client_gen.go",
			},
			want: want{
				err: errors.New("generated file is not valid Go: <dir>/client_gen.go:3:27: missing ',' in parameter list; line 3 is: func GetOrder() (*invalid type, error) {"),
			},
		},
		{
			// Boundary: a zero-length file. The line at the error position is empty, so no line is attached
			name: "returns an error without a line for an empty file",
			args: args{
				files: map[string]string{
					"query_gen.go": "",
				},
				query: "query_gen.go",
			},
			want: want{
				err: errors.New("generated file is not valid Go: <dir>/query_gen.go:1:1: expected 'package', found 'EOF'"),
			},
		},
		{
			// Boundary: the error position is on the last line, which does not end with a newline
			name: "returns an error with the last line for a truncated file",
			args: args{
				files: map[string]string{
					"query_gen.go": "package domain\n\nfunc GetOrder(",
				},
				query: "query_gen.go",
			},
			want: want{
				err: errors.New("generated file is not valid Go: <dir>/query_gen.go:3:15: expected ')', found 'EOF'; line 3 is: func GetOrder("),
			},
		},
		{
			name: "returns a read error when the output is a directory",
			args: args{
				files: map[string]string{
					"query_gen.go/": "",
				},
				query: "query_gen.go",
			},
			want: want{
				err: errors.New("read generated file: read <dir>/query_gen.go: is a directory"),
			},
		},
		{
			// The load errors of the bound packages are attached as a clue to why unreadable code was produced
			name: "attaches the load errors of bound packages to the error",
			args: args{
				files: map[string]string{
					"query_gen.go": "package domain\n\ntype GetStatus struct {\n\tStatus invalid type `json:\"status\"`\n}\n",
				},
				query:        "query_gen.go",
				bindPackages: []string{unloadablePackage},
			},
			want: want{
				err: errors.New("generated file is not valid Go: <dir>/query_gen.go:4:17: expected ';', found 'type'; line 4 is: Status invalid type `json:\"status\"`; packages were loaded with errors: package " + unloadablePackage + " was loaded with errors: build constraints exclude all Go files in <repo>/testdata/integration/bind-unloadable-package/domain"),
			},
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			dir := t.TempDir()
			writeOutputFiles(t, dir, tt.args.files)

			binder := typebind.New()
			if err := binder.Load(tt.args.bindPackages...); err != nil {
				t.Fatalf("failed to load bind packages: %v", err)
			}

			// output returns the output configuration with name as a file in the output directory. If empty, it is not defined
			output := func(name string) config.PackageConfig {
				if name == "" {
					return config.PackageConfig{}
				}

				return config.PackageConfig{Filename: filepath.Join(dir, name)}
			}
			cfg := &config.Config{
				ModelGen:  output(tt.args.model),
				QueryGen:  output(tt.args.query),
				ClientGen: output(tt.args.client),
			}

			err := validateOutputs(cfg, &packageCache{gqlgen: nil, binder: binder})

			if got := maskTestDirs(t, err, dir); !cmputil.EqualErrorMessage(tt.want.err, got) {
				t.Errorf("error:\nwant: %v\n got: %v", tt.want.err, got)
			}
		})
	}
}

func TestPackageErrorMessages(t *testing.T) {
	t.Parallel()

	type args struct {
		pkgErrs []error
	}

	type want struct {
		messages []string
	}

	tests := []struct {
		name string
		args args
		want want
	}{
		{
			// Boundary: no errors
			name: "returns empty when there are no errors",
			args: args{
				pkgErrs: nil,
			},
			want: want{
				messages: []string{},
			},
		},
		{
			// gqlgen returns errors in map iteration order, so the order is fixed
			name: "sorts by message in ascending order and removes duplicates",
			args: args{
				pkgErrs: []error{
					errors.New("order.go:12:9: undefined: OrderID"),
					errors.New("domain.go:5:2: could not import example.com/shop/money"),
					errors.New("order.go:12:9: undefined: OrderID"),
				},
			},
			want: want{
				messages: []string{
					"domain.go:5:2: could not import example.com/shop/money",
					"order.go:12:9: undefined: OrderID",
				},
			},
		},
		{
			// Boundary: 3 errors, equal to the limit, are all returned, without a count of the rest
			name: "returns all of them when there are 3",
			args: args{
				pkgErrs: []error{
					errors.New("order.go:12:9: undefined: OrderStatus"),
					errors.New("order.go:11:9: undefined: OrderNumber"),
					errors.New("order.go:10:9: undefined: OrderID"),
				},
			},
			want: want{
				messages: []string{
					"order.go:10:9: undefined: OrderID",
					"order.go:11:9: undefined: OrderNumber",
					"order.go:12:9: undefined: OrderStatus",
				},
			},
		},
		{
			name: "returns the first 3 and the count of the rest when there are more than 3",
			args: args{
				pkgErrs: []error{
					errors.New("order.go:14:9: undefined: CanceledAt"),
					errors.New("order.go:13:9: undefined: OrderedAt"),
					errors.New("order.go:12:9: undefined: OrderStatus"),
					errors.New("order.go:11:9: undefined: OrderNumber"),
					errors.New("order.go:10:9: undefined: OrderID"),
				},
			},
			want: want{
				messages: []string{
					"order.go:10:9: undefined: OrderID",
					"order.go:11:9: undefined: OrderNumber",
					"order.go:12:9: undefined: OrderStatus",
					"and 2 more",
				},
			},
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			got := packageErrorMessages(tt.args.pkgErrs)

			if diff := cmp.Diff(tt.want.messages, got); diff != "" {
				t.Errorf("messages diff(-want +got): %s", diff)
			}
		})
	}
}

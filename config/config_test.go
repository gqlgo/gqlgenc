package config

import (
	"errors"
	"runtime"
	"testing"

	"github.com/goccy/go-yaml"
	"github.com/google/go-cmp/cmp"
	"github.com/google/go-cmp/cmp/cmpopts"

	"github.com/Yamashou/gqlgenc/v3/internal/cmputil"
)

func TestLoadConfig(t *testing.T) {
	t.Parallel()

	type args struct {
		file string
	}

	type want struct {
		config         *Config
		schemaFilename []string
		err            error
	}

	tests := []struct {
		name       string
		args       args
		want       want
		skipOnGOOS string // The OS on which to skip this test (for example "windows", "!windows")
	}{
		{
			name: "an error when the configuration file does not exist",
			args: args{
				file: "doesnotexist.yml",
			},
			want: want{
				err: errors.New("unable to read config: open doesnotexist.yml: no such file or directory"),
			},
		},
		{
			name: "a malformed configuration file is an error",
			args: args{
				file: "testdata/cfg/malformedconfig.yml",
			},
			want: want{
				err: errors.New("unable to parse config: [1:1] string was used where mapping is expected\n>  1 | asdf\n       ^\n"), //nolint:revive // to match the actual error message
			},
		},
		{
			name: "an error when there is an unknown key",
			args: args{
				file: "testdata/cfg/unknownkeys.yml",
			},
			want: want{
				err: errors.New("unable to parse config: [1:1] unknown field \"unknown\"\n>  1 | unknown: foo\n       ^\n   2 | schema:\n   3 |   files:\n   4 |     - outer\n   5 | "),
			},
		},
		{
			name: "an error when both schema.files and schema.endpoint are set",
			args: args{
				file: "testdata/cfg/schema_endpoint.yml",
			},
			want: want{
				err: errors.New("'schema.files' and 'schema.endpoint' both specified. Use files to load from local files, use endpoint to load from a remote server (using introspection)"),
			},
		},
		{
			name: "an error when neither schema nor endpoint is set",
			args: args{
				file: "testdata/cfg/no_source.yml",
			},
			want: want{
				err: errors.New("neither 'schema' nor 'endpoint' specified. Use schema to load from a local file, use endpoint to load from a remote server (using introspection)"),
			},
		},
		{
			name: "an error when neither generate.query.file nor generate.model.file is defined",
			args: args{
				file: "testdata/cfg/no_generator.yml",
			},
			want: want{
				err: errors.New("neither 'generate.query.file' nor 'generate.model.file' specified, at least one generation target is required"),
			},
		},
		{
			name: "an error when generate.client.file is set without generate.query.file",
			args: args{
				file: "testdata/cfg/client_without_query.yml",
			},
			want: want{
				err: errors.New("'generate.client.file' is set, 'generate.query.file' must be set"),
			},
		},
		{
			// model can be omitted when autobind uses models already generated on the server side (gqlgen)
			name: "loads without generate.model.file when generate.query.file is set",
			args: args{
				file: "testdata/cfg/skip_model.yml",
			},
			want: want{},
		},
		{
			name: "loads a configuration with generate.query.getters correctly",
			args: args{
				file: "testdata/cfg/generate_getters.yml",
			},
			want: want{
				config: &Config{
					SchemaFiles: []string{
						"testdata/cfg/glob/bar/bar with spaces.graphql",
						"testdata/cfg/glob/foo/foo.graphql",
					},
					Query:           []string{"./queries/*.graphql"},
					ModelGen:        PackageConfig{Package: "gen", ImportPath: "github.com/Yamashou/gqlgenc/v3/config/gen"},
					ModelOnlyUsed:   true,
					QueryGen:        PackageConfig{Package: "gen", ImportPath: "github.com/Yamashou/gqlgenc/v3/config/gen"},
					GenerateGetters: true,
					ClientGen:       PackageConfig{Package: "gen", ImportPath: "github.com/Yamashou/gqlgenc/v3/config/gen"},
				},
			},
		},
		{
			// The default is true (only the Input / Enum types used by queries are generated). With false,
			// every Input / Enum type in the schema is generated
			name: "loads a configuration with generate.model.onlyUsed set to false correctly",
			args: args{
				file: "testdata/cfg/model_only_used_false.yml",
			},
			want: want{
				config: &Config{
					SchemaFiles: []string{
						"testdata/cfg/glob/bar/bar with spaces.graphql",
						"testdata/cfg/glob/foo/foo.graphql",
					},
					Query:         []string{"./queries/*.graphql"},
					ModelGen:      PackageConfig{Package: "gen", ImportPath: "github.com/Yamashou/gqlgenc/v3/config/gen"},
					ModelOnlyUsed: false,
					QueryGen:      PackageConfig{Package: "gen", ImportPath: "github.com/Yamashou/gqlgenc/v3/config/gen"},
					ClientGen:     PackageConfig{Package: "gen", ImportPath: "github.com/Yamashou/gqlgenc/v3/config/gen"},
				},
			},
		},
		{
			name: "loads a configuration with schema.federation.version correctly",
			args: args{
				file: "testdata/cfg/federation.yml",
			},
			want: want{
				config: &Config{
					SchemaFiles: []string{
						"testdata/cfg/glob/bar/bar with spaces.graphql",
						"testdata/cfg/glob/foo/foo.graphql",
					},
					FederationVersion: 2,
					Query:             []string{"./queries/*.graphql"},
					ModelGen:          PackageConfig{Package: "gen", ImportPath: "github.com/Yamashou/gqlgenc/v3/config/gen"},
					ModelOnlyUsed:     true,
					QueryGen:          PackageConfig{Package: "gen", ImportPath: "github.com/Yamashou/gqlgenc/v3/config/gen"},
				},
			},
		},
		{
			// A configuration with endpoint has no schema files
			name: "loads a configuration with schema.endpoint correctly",
			args: args{
				file: "testdata/cfg/endpoint_only.yml",
			},
			want: want{
				config: &Config{
					Endpoint:      &EndPointConfig{URL: "http://mock-server.example.com/graphql"},
					Query:         []string{"./queries/*.graphql"},
					ModelGen:      PackageConfig{Package: "gen", ImportPath: "github.com/Yamashou/gqlgenc/v3/config/gen"},
					ModelOnlyUsed: true,
					QueryGen:      PackageConfig{Package: "gen", ImportPath: "github.com/Yamashou/gqlgenc/v3/config/gen"},
					ClientGen:     PackageConfig{Package: "gen", ImportPath: "github.com/Yamashou/gqlgenc/v3/config/gen"},
				},
			},
		},
		{
			// Boundary: a glob is written, but no file matches it
			name: "an error when schema.files matches no file",
			args: args{
				file: "testdata/cfg/schema_no_match.yml",
			},
			want: want{
				err: errors.New("neither 'schema' nor 'endpoint' specified. Use schema to load from a local file, use endpoint to load from a remote server (using introspection)"),
			},
		},
		{
			name: "loads a configuration with bind.type correctly",
			args: args{
				file: "testdata/cfg/bind_named.yml",
			},
			want: want{
				config: &Config{
					SchemaFiles: []string{
						"testdata/cfg/glob/bar/bar with spaces.graphql",
						"testdata/cfg/glob/foo/foo.graphql",
					},
					Query:        []string{"./queries/*.graphql"},
					TypeAutobind: []string{"github.com/example/myapp/domain"},
					Models: map[string]string{
						"Email":     "github.com/example/myapp/domain.Email",
						"Timestamp": "github.com/99designs/gqlgen/graphql.Time",
					},
					ModelOnlyUsed: true,
					QueryGen:      PackageConfig{Package: "gen", ImportPath: "github.com/Yamashou/gqlgenc/v3/config/gen"},
				},
			},
		},
		{
			// Boundary: only the name of the type to bind is written, without the target
			name: "an error when bind.type.named has no model",
			args: args{
				file: "testdata/cfg/bind_named_without_model.yml",
			},
			want: want{
				err: errors.New("'bind.type.named.Email.model' is required"),
			},
		},
		{
			// Only model can be written in bind.type.named. gqlgen configuration keys (such as forceGenerate) are not accepted
			name: "an error when bind.type.named has a key other than model",
			args: args{
				file: "testdata/cfg/bind_named_unknown_key.yml",
			},
			want: want{
				err: errors.New("unable to parse config: [15:9] unknown field \"forceGenerate\"\n  12 |     named:\n  13 |       Email:\n  14 |         model: github.com/example/myapp/domain.Email\n> 15 |         forceGenerate: true\n               ^\n"), //nolint:revive // to match the actual error message
			},
		},
		{
			name: "loads schema files with a glob pattern (Windows)",
			args: args{
				file: "testdata/cfg/glob.yml",
			},
			want: want{
				schemaFilename: []string{
					`testdata\cfg\glob\bar\bar with spaces.graphql`,
					`testdata\cfg\glob\foo\foo.graphql`,
				},
			},
			skipOnGOOS: "!windows",
		},
		{
			name: "loads schema files with a glob pattern (non-Windows)",
			args: args{
				file: "testdata/cfg/glob.yml",
			},
			want: want{
				schemaFilename: []string{
					"testdata/cfg/glob/bar/bar with spaces.graphql",
					"testdata/cfg/glob/foo/foo.graphql",
				},
			},
			skipOnGOOS: "windows",
		},
		{
			name: "an error when a nonexistent directory is given (Windows)",
			args: args{
				file: "testdata/cfg/unwalkable.yml",
			},
			want: want{
				err: errors.New(`schema files: walk "not_walkable/": CreateFile not_walkable/: The system cannot find the file specified.`), //nolint:revive // to match the actual error message
			},
			skipOnGOOS: "!windows",
		},
		{
			name: "an error when a nonexistent directory is given (non-Windows)",
			args: args{
				file: "testdata/cfg/unwalkable.yml",
			},
			want: want{
				err: errors.New(`schema files: walk "not_walkable/": lstat not_walkable/: no such file or directory`),
			},
			skipOnGOOS: "windows",
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			// Check skipOnGOOS
			if tt.skipOnGOOS != "" {
				if tt.skipOnGOOS[0] == '!' {
					// The "!windows" form: skip on every OS except the given one
					if runtime.GOOS != tt.skipOnGOOS[1:] {
						t.Skipf("Skipping test on %s", runtime.GOOS)
					}
				} else {
					// The "windows" form: skip on the given OS
					if runtime.GOOS == tt.skipOnGOOS {
						t.Skipf("Skipping test on %s", runtime.GOOS)
					}
				}
			}

			got, err := LoadConfig(tt.args.file)

			// Check the error (including the message. cmp.Comparer does not apply to a bare error at the
			// top level, so the cmputil helper is used as a boolean)
			if !cmputil.EqualErrorMessage(tt.want.err, err) {
				t.Errorf("error = %v, want %v", err, tt.want.err)
			}

			// Check schemaFilename
			if len(tt.want.schemaFilename) > 0 {
				if got == nil {
					t.Error("config = nil, want non-nil")
					return
				}
				if diff := cmp.Diff(tt.want.schemaFilename, got.SchemaFiles); diff != "" {
					t.Errorf("schemaFilename diff(-want +got): %s", diff)
				}
			}

			// Check the config in detail
			if tt.want.config != nil {
				// Output file names are absolute paths of the running environment, so they are not compared
				opts := []cmp.Option{
					cmpopts.IgnoreFields(PackageConfig{}, "Filename"),
				}
				if diff := cmp.Diff(tt.want.config, got, opts...); diff != "" {
					t.Errorf("diff(-want +got): %s", diff)
				}
			}
		})
	}
}

func TestHeaderUnmarshalYAML(t *testing.T) {
	t.Parallel()

	type args struct {
		yamlSource string
	}

	type want struct {
		header Header
		err    error
	}

	tests := []struct {
		name string
		args args
		want want
	}{
		{
			// The scalar form documented in the README
			name: "a string scalar is decoded as a one-element list",
			args: args{
				yamlSource: `Authorization: "Bearer token"`,
			},
			want: want{
				header: Header{
					"Authorization": []string{"Bearer token"},
				},
			},
		},
		{
			name: "a string list is decoded as is",
			args: args{
				yamlSource: `Accept: ["application/json", "text/plain"]`,
			},
			want: want{
				header: Header{
					"Accept": []string{"application/json", "text/plain"},
				},
			},
		},
		{
			name: "a value that is neither a string nor a string list is an error",
			args: args{
				yamlSource: `Authorization: 123`,
			},
			want: want{
				err: cmpopts.AnyError,
			},
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			var got Header
			err := yaml.Unmarshal([]byte(tt.args.yamlSource), &got)

			if diff := cmp.Diff(tt.want.err, err, cmpopts.EquateErrors()); diff != "" {
				t.Errorf("error diff(-want +got): %s", diff)
			}

			if diff := cmp.Diff(tt.want.header, got); diff != "" {
				t.Errorf("diff(-want +got): %s", diff)
			}
		})
	}
}

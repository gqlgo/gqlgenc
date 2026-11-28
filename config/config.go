// Package config loads the configuration file (.gqlgenc.yml).
//
// Config holds only the configuration values. It does not hold what is loaded from the configuration, such as
// the schema, the queries, or Go type bindings; the caller (main) loads those in order.
package config

import (
	"errors"
	"fmt"
	"maps"
	"net/http"
	"os"
	"slices"
	"strings"

	"github.com/goccy/go-yaml"
)

// errNoSchemaSource is returned when neither a local schema nor a remote
// endpoint is configured.
var errNoSchemaSource = errors.New("neither 'schema' nor 'endpoint' specified. Use schema to load from a local file, use endpoint to load from a remote server (using introspection)")

// Config is the configuration loaded from the configuration file. LoadConfig builds it from fileConfig.
// It does not mirror the YAML shape (fileConfig); it is shaped for use by each phase of generation.
type Config struct {
	// SchemaFiles is the list of schema files (sorted by name) expanded from the globs in schema.files.
	// Exactly one of SchemaFiles and Endpoint is set.
	SchemaFiles []string
	// Endpoint is schema.endpoint: the server from which the schema is fetched via introspection.
	Endpoint *EndPointConfig
	// FederationVersion is schema.federation.version. If 0, Apollo Federation directives are not added to
	// the schema.
	FederationVersion int

	// Query is query.files: the globs of the query files.
	Query []string

	// TypeAutobind is bind.type.packages: the packages whose same-named Go types schema types are bound to.
	TypeAutobind []string
	// Models is bind.type.named: the bound Go type ("import/path.TypeName") for each schema type name.
	Models map[string]string
	// FragmentAutobind is bind.fragment.packages: the packages whose same-named Go types fragments are bound to.
	FragmentAutobind []string

	// ModelGen is the output location of generate.model.file. It is optional (IsDefined is false).
	ModelGen PackageConfig
	// ModelOnlyUsed reports whether only the Input / Enum types used by the queries are generated (default true).
	// When false, every Input / Enum type in the schema is generated.
	ModelOnlyUsed bool
	// QueryGen is the output location of generate.query.file. It is optional.
	QueryGen PackageConfig
	// GenerateGetters is generate.query.getters: whether getters are generated for response types.
	GenerateGetters bool
	// ClientGen is the output location of generate.client.file. It is optional.
	ClientGen PackageConfig
}

// fileConfig is the on-disk .gqlgenc.yml schema. gqlgenc owns this schema and
// translates it into Config; the raw gqlgen config is not exposed. The gqlgen
// settings that v3 always requires (json/v2 tags, etc.) are fixed internally.
type fileConfig struct {
	Schema   schemaConfig   `yaml:"schema"`
	Query    queryConfig    `yaml:"query"`
	Bind     bindConfig     `yaml:"bind,omitempty"`
	Generate generateConfig `yaml:"generate"`
}

// schemaConfig is the schema source: local files or a remote endpoint (exactly
// one), plus the Apollo Federation setting that shapes how the schema parses.
type schemaConfig struct {
	Files      []string          `yaml:"files,omitempty"`
	Endpoint   *EndPointConfig   `yaml:"endpoint,omitempty"`
	Federation *federationConfig `yaml:"federation,omitempty"`
}

// federationConfig enables Apollo Federation schema directives of the given version.
type federationConfig struct {
	Version int `yaml:"version"`
}

// queryConfig is the query source files.
type queryConfig struct {
	Files []string `yaml:"files,omitempty"`
}

// bindConfig binds GraphQL names to existing Go types: type binds schema types,
// fragment binds query fragments. Bindings affect all generation (models and
// query response types), so they are kept separate from the generation outputs.
type bindConfig struct {
	Type     typeBindConfig     `yaml:"type,omitempty"`
	Fragment fragmentBindConfig `yaml:"fragment,omitempty"`
}

// typeBindConfig binds schema types: packages binds type names to same-named Go
// types in the listed packages, named binds individual GraphQL types to Go types.
type typeBindConfig struct {
	Packages []string                   `yaml:"packages,omitempty"`
	Named    map[string]namedTypeConfig `yaml:"named,omitempty"`
}

// namedTypeConfig is the binding of one GraphQL type in bind.type.named.
type namedTypeConfig struct {
	// Model is the bound Go type (in the form "import/path.TypeName").
	Model string `yaml:"model"`
}

// fragmentBindConfig binds fragment names to same-named Go types in the listed packages.
type fragmentBindConfig struct {
	Packages []string `yaml:"packages,omitempty"`
}

// generateConfig lists the files to generate. model is optional: when set the
// query's input and enum types are generated, when omitted they are shared via
// bind.type.packages. The package of each file is inferred from its directory.
type generateConfig struct {
	Model  generateModelConfig  `yaml:"model,omitempty"`
	Query  generateQueryConfig  `yaml:"query,omitempty"`
	Client generateClientConfig `yaml:"client,omitempty"`
}

// generateModelConfig is the generated input/enum model output. onlyUsed
// (default true) restricts generation to the input/enum types the queries
// actually use; set false to generate every input/enum type in the schema.
type generateModelConfig struct {
	File     string `yaml:"file,omitempty"`
	OnlyUsed *bool  `yaml:"onlyUsed,omitempty"`
}

// generateQueryConfig is the generated query_gen.go output: the response types
// (file) and the getter toggle (which applies to all types generated into the
// file, fragment types included).
type generateQueryConfig struct {
	File    string `yaml:"file,omitempty"`
	Getters bool   `yaml:"getters,omitempty"`
}

// generateClientConfig is the generated typed client output.
type generateClientConfig struct {
	File string `yaml:"file,omitempty"`
}

// LoadConfig reads, parses and validates a .gqlgenc.yml file and translates it
// into Config.
func LoadConfig(configFilename string) (*Config, error) {
	configContent, err := os.ReadFile(configFilename)
	if err != nil {
		return nil, fmt.Errorf("unable to read config: %w", err)
	}

	var fc fileConfig
	yamlDecoder := yaml.NewDecoder(strings.NewReader(os.ExpandEnv(string(configContent))), yaml.DisallowUnknownField())
	if err := yamlDecoder.Decode(&fc); err != nil {
		return nil, fmt.Errorf("unable to parse config: %w", err)
	}

	// validation
	hasFiles := len(fc.Schema.Files) > 0
	hasEndpoint := fc.Schema.Endpoint != nil
	if hasFiles && hasEndpoint {
		return nil, errors.New("'schema.files' and 'schema.endpoint' both specified. Use files to load from local files, use endpoint to load from a remote server (using introspection)")
	}
	if !hasFiles && !hasEndpoint {
		return nil, errNoSchemaSource
	}
	if len(fc.Query.Files) == 0 {
		return nil, errors.New("'query.files' is required")
	}
	if fc.Generate.Query.File == "" && fc.Generate.Model.File == "" {
		return nil, errors.New("neither 'generate.query.file' nor 'generate.model.file' specified, at least one generation target is required")
	}
	if fc.Generate.Client.File != "" && fc.Generate.Query.File == "" {
		return nil, errors.New("'generate.client.file' is set, 'generate.query.file' must be set")
	}

	var models map[string]string
	for _, typeName := range slices.Sorted(maps.Keys(fc.Bind.Type.Named)) {
		model := fc.Bind.Type.Named[typeName].Model
		if model == "" {
			return nil, fmt.Errorf("'bind.type.named.%s.model' is required", typeName)
		}
		if models == nil {
			models = make(map[string]string, len(fc.Bind.Type.Named))
		}
		models[typeName] = model
	}

	var federationVersion int
	if fc.Schema.Federation != nil {
		federationVersion = fc.Schema.Federation.Version
	}

	c := Config{
		SchemaFiles:       nil,
		Endpoint:          fc.Schema.Endpoint,
		FederationVersion: federationVersion,
		Query:             fc.Query.Files,
		TypeAutobind:      fc.Bind.Type.Packages,
		Models:            models,
		FragmentAutobind:  fc.Bind.Fragment.Packages,
		ModelGen:          PackageConfig{},
		ModelOnlyUsed:     fc.Generate.Model.OnlyUsed == nil || *fc.Generate.Model.OnlyUsed,
		QueryGen:          PackageConfig{},
		GenerateGetters:   fc.Generate.Query.Getters,
		ClientGen:         PackageConfig{},
	}

	// For each output location, make the file name absolute and derive the package name and import path from the
	// directory. model can be omitted when the models already generated on the server side (gqlgen) are used via autobind.
	outputs := []struct {
		key      string
		filename string
		output   *PackageConfig
	}{
		{key: "generate.model.file", filename: fc.Generate.Model.File, output: &c.ModelGen},
		{key: "generate.query.file", filename: fc.Generate.Query.File, output: &c.QueryGen},
		{key: "generate.client.file", filename: fc.Generate.Client.File, output: &c.ClientGen},
	}
	for _, o := range outputs {
		*o.output, err = newPackageConfig(o.filename)
		if err != nil {
			return nil, fmt.Errorf("%s: %w", o.key, err)
		}
	}

	if hasFiles {
		c.SchemaFiles, err = schemaFilenames(fc.Schema.Files)
		if err != nil {
			return nil, err
		}
		// If the globs match no file, there is nothing to load the schema from.
		if len(c.SchemaFiles) == 0 {
			return nil, errNoSchemaSource
		}
	}

	return &c, nil
}

// EndPointConfig are the allowed options for the 'endpoint' config.
type EndPointConfig struct {
	Headers Header `yaml:"headers,omitempty"`
	URL     string `yaml:"url"`
}

// Header is the YAML representation of HTTP headers. A value can be either a string or a list of strings.
//
//	headers:
//	  Authorization: "Bearer token"
//	  Accept: ["application/json", "text/plain"]
type Header http.Header

// UnmarshalYAML accepts both string scalars and lists of strings as header values.
func (h *Header) UnmarshalYAML(unmarshal func(any) error) error {
	var raw map[string]any
	if err := unmarshal(&raw); err != nil {
		return err
	}

	result := make(Header, len(raw))
	for key, value := range raw {
		switch v := value.(type) {
		case string:
			result[key] = []string{v}
		case []any:
			values := make([]string, 0, len(v))
			for _, item := range v {
				s, ok := item.(string)
				if !ok {
					return fmt.Errorf("header %q: values must be strings, got %T", key, item)
				}
				values = append(values, s)
			}
			result[key] = values
		default:
			return fmt.Errorf("header %q: value must be a string or a list of strings, got %T", key, value)
		}
	}

	*h = result

	return nil
}

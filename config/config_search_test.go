package config

import (
	"context"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"sync"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/99designs/gqlgen/codegen/config"

	"github.com/vektah/gqlparser/v2/ast"
)

const minimalConfig = `schema:
  - schema.graphql
client:
  filename: ./gen/client.go
  package: gen
`

// writeFile writes content to dir/name, creating dir.
func writeFile(t *testing.T, dir, name, content string) string {
	t.Helper()

	require.NoError(t, os.MkdirAll(dir, 0o755))

	path := filepath.Join(dir, name)
	require.NoError(t, os.WriteFile(path, []byte(content), 0o644))

	return path
}

// TestFindConfigFile verifies which config file is found: the closest one walking up
// the tree, and in one directory the first of .gqlgenc.yml, gqlgenc.yml and gqlgenc.yaml.
func TestFindConfigFile(t *testing.T) {
	t.Parallel()

	t.Run("a config in a parent directory is found", func(t *testing.T) {
		t.Parallel()

		root := t.TempDir()
		want := writeFile(t, root, "gqlgenc.yml", minimalConfig)
		child := filepath.Join(root, "a", "b")
		require.NoError(t, os.MkdirAll(child, 0o755))

		got, err := FindConfigFile(child)
		require.NoError(t, err)
		require.Equal(t, want, got)
	})

	t.Run("the closest config wins", func(t *testing.T) {
		t.Parallel()

		root := t.TempDir()
		writeFile(t, root, "gqlgenc.yml", minimalConfig)
		want := writeFile(t, filepath.Join(root, "a"), "gqlgenc.yaml", minimalConfig)
		child := filepath.Join(root, "a", "b")
		require.NoError(t, os.MkdirAll(child, 0o755))

		got, err := FindConfigFile(child)
		require.NoError(t, err)
		require.Equal(t, want, got)
	})

	t.Run("in one directory .gqlgenc.yml comes before gqlgenc.yml and gqlgenc.yaml", func(t *testing.T) {
		t.Parallel()

		root := t.TempDir()
		writeFile(t, root, "gqlgenc.yaml", minimalConfig)
		yml := writeFile(t, root, "gqlgenc.yml", minimalConfig)

		got, err := FindConfigFile(root)
		require.NoError(t, err)
		require.Equal(t, yml, got)

		dotYml := writeFile(t, root, ".gqlgenc.yml", minimalConfig)

		got, err = FindConfigFile(root)
		require.NoError(t, err)
		require.Equal(t, dotYml, got)
	})

	t.Run("no config up to the root is an error that names the directory", func(t *testing.T) {
		t.Parallel()

		dir := t.TempDir()

		_, err := FindConfigFile(dir)
		require.ErrorIs(t, err, os.ErrNotExist)
		require.ErrorContains(t, err, "got="+dir)
	})

	t.Run("a directory that does not exist is an error", func(t *testing.T) {
		t.Parallel()

		dir := filepath.Join(t.TempDir(), "missing")

		_, err := FindConfigFile(dir)
		require.ErrorIs(t, err, os.ErrNotExist)
		require.ErrorContains(t, err, "unable to get directory")
	})
}

// TestLoadConfigFromDefaultLocations verifies that the config found from a child
// directory is loaded, and that a missing config is an error.
func TestLoadConfigFromDefaultLocations(t *testing.T) {
	t.Parallel()

	t.Run("the config of a parent directory is loaded", func(t *testing.T) {
		t.Parallel()

		// Paths in a config are relative to the working directory, not to the
		// config file, so the schema is written with an absolute path here.
		root := t.TempDir()
		schemaFile := writeFile(t, root, "schema.graphql", "type Query { name: String! }")
		writeFile(t, root, "gqlgenc.yml", "schema:\n  - "+schemaFile+"\nclient:\n  filename: ./gen/client.go\n  package: gen\n")
		child := filepath.Join(root, "a")
		require.NoError(t, os.MkdirAll(child, 0o755))

		cfg, err := LoadConfigFromDefaultLocations(child)
		require.NoError(t, err)
		require.Equal(t, "gen", cfg.Client.Package)
		require.True(t, cfg.SchemaFilename.Has(schemaFile))
		require.False(t, cfg.SchemaFilename.Has("other.graphql"))
	})

	t.Run("no config is an error", func(t *testing.T) {
		t.Parallel()

		_, err := LoadConfigFromDefaultLocations(t.TempDir())
		require.ErrorIs(t, err, os.ErrNotExist)
	})
}

// TestLoadConfig_schemaFile verifies the errors for a schema file that cannot be read.
func TestLoadConfig_schemaFile(t *testing.T) {
	t.Parallel()

	t.Run("a schema file that does not exist is an error", func(t *testing.T) {
		t.Parallel()

		cfgFile := writeFile(t, t.TempDir(), "gqlgenc.yml", minimalConfig)

		_, err := LoadConfig(cfgFile)
		require.ErrorContains(t, err, "unable to open schema")
		require.ErrorIs(t, err, os.ErrNotExist)
	})
}

// TestConfig_LoadSchema_local verifies loading the schema from local sources.
func TestConfig_LoadSchema_local(t *testing.T) {
	t.Parallel()

	localConfig := func(schema string) *Config {
		return &Config{
			SchemaFilename: StringList{"schema.graphql"},
			GQLConfig: &config.Config{
				Sources: []*ast.Source{{Name: "schema.graphql", Input: schema}},
			},
		}
	}

	t.Run("a schema with a Query type", func(t *testing.T) {
		t.Parallel()

		cfg := localConfig(`type Query { name: String! }`)

		require.NoError(t, cfg.LoadSchema(context.Background()))
		require.NotNil(t, cfg.GQLConfig.Schema.Query.Fields.ForName("name"))
	})

	t.Run("a schema without a Query type gets an empty one", func(t *testing.T) {
		t.Parallel()

		cfg := localConfig(`type Mutation { rename(name: String!): String! }`)

		require.NoError(t, cfg.LoadSchema(context.Background()))

		schema := cfg.GQLConfig.Schema
		require.NotNil(t, schema.Query)
		require.Equal(t, "Query", schema.Query.Name)
		require.Empty(t, schema.Query.Fields)
		require.Same(t, schema.Query, schema.Types["Query"])
		require.NotNil(t, schema.Mutation)
	})

	t.Run("a schema that is not valid is an error", func(t *testing.T) {
		t.Parallel()

		cfg := localConfig(`type Query { name: Unknown! }`)

		err := cfg.LoadSchema(context.Background())
		require.ErrorContains(t, err, "load local schema failed")
		require.ErrorContains(t, err, "Unknown")
	})
}

// TestConfig_LoadSchema_endpointHeaders verifies that the headers of the endpoint are
// sent with every request made to load the schema.
func TestConfig_LoadSchema_endpointHeaders(t *testing.T) {
	t.Parallel()

	response, err := os.ReadFile("testdata/remote/response_ok.json")
	require.NoError(t, err)

	var (
		mutex          sync.Mutex
		authorizations []string
		tenants        []string
	)

	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		mutex.Lock()
		authorizations = append(authorizations, r.Header.Get("Authorization"))
		tenants = append(tenants, r.Header.Get("X-Tenant"))
		mutex.Unlock()

		_, _ = w.Write(response)
	}))
	t.Cleanup(server.Close)

	cfg := &Config{
		GQLConfig: &config.Config{},
		Endpoint: &EndPointConfig{
			URL:     server.URL,
			Headers: map[string]string{"Authorization": "Bearer token", "X-Tenant": "acme"},
		},
	}

	require.NoError(t, cfg.LoadSchema(context.Background()))

	mutex.Lock()
	defer mutex.Unlock()

	require.NotEmpty(t, authorizations)

	for i := range authorizations {
		require.Equal(t, "Bearer token", authorizations[i])
		require.Equal(t, "acme", tenants[i])
	}
}

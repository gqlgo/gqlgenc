package main

import (
	"context"
	"fmt"
	"os"
	"path/filepath"

	gqlgenconfig "github.com/99designs/gqlgen/codegen/config"

	"github.com/Yamashou/gqlgenc/v3/config"
	"github.com/Yamashou/gqlgenc/v3/internal/perf"
	"github.com/Yamashou/gqlgenc/v3/plugins"
	"github.com/Yamashou/gqlgenc/v3/queryparser"

	"github.com/vektah/gqlparser/v2/ast"
)

var configFilenames = []string{".gqlgenc.yml", "gqlgenc.yml", ".gqlgenc.yaml", "gqlgenc.yaml"}

func run(ctx context.Context, configFiles ...string) error {
	if len(configFiles) == 0 {
		cfgFile, err := config.FindConfigFile(".", configFilenames)
		if err != nil {
			return fmt.Errorf("failed to find config file: %w", err)
		}
		configFiles = []string{cfgFile}
	}

	// Processing chdirs into each configuration file's directory, so convert every path to an absolute
	// path first, before later relative paths can no longer be resolved.
	for i, configFile := range configFiles {
		absPath, err := filepath.Abs(configFile)
		if err != nil {
			return fmt.Errorf("failed to resolve config path %s: %w", configFile, err)
		}
		configFiles[i] = absPath
	}

	// When one process handles multiple configurations, reuse the package cache (go list and type-check
	// results) across configurations to avoid reloading. The cache is not thread-safe, so process them serially.
	cache := newPackageCache()
	for _, configFile := range configFiles {
		if err := generate(ctx, configFile, cache); err != nil {
			if len(configFiles) > 1 {
				return fmt.Errorf("%s: %w", configFile, err)
			}
			return err
		}
	}

	return nil
}

// generate generates the outputs of one configuration file.
func generate(ctx context.Context, configFile string, cache *packageCache) error {
	// Relative paths in the configuration are resolved against the configuration file's directory.
	if err := os.Chdir(filepath.Dir(configFile)); err != nil {
		return fmt.Errorf("failed to change directory: %w", err)
	}

	endLoadConfig := perf.Region(ctx, "config.LoadConfig")
	cfg, err := config.LoadConfig(configFile)
	endLoadConfig()
	if err != nil {
		return fmt.Errorf("failed to load config: %w", err)
	}

	// Back up the previous outputs from the output locations before loading anything, so that loading an
	// output package as a binding target does not pick up types from the previous generated code. They are
	// backed up rather than deleted so the previous outputs can be restored when generation fails because
	// of a mistake in the schema or queries (gqlgo/gqlgenc#322).
	endBackup := perf.Region(ctx, "backupOutputs")
	backups, err := backupOutputs(cfg, cache)
	endBackup()
	if err != nil {
		return fmt.Errorf("failed to back up outputs: %w", err)
	}
	// Restore the previous outputs even when exiting via panic. After a successful run or a restore on error,
	// every backup is already settled, so this changes nothing.
	defer func() {
		_ = restoreOutputBackups(backups)
	}()

	if err := generateOutputs(ctx, cfg, cache, backups); err != nil {
		if restoreErr := restoreOutputBackups(backups); restoreErr != nil {
			return fmt.Errorf("%w; failed to restore outputs: %w", err, restoreErr)
		}

		return err
	}

	// Evict the generated packages from the cache so that a later configuration binding the same package
	// reloads it in its post-generation state.
	for _, output := range outputConfigs(cfg) {
		cache.evict(output)
	}

	return nil
}

// generateOutputs loads the schema and queries, binds Go types, generates code, and adopts the generated result.
//
// Precondition: backups are the backups returned by backupOutputs(cfg, cache), and no previous outputs remain
// in the output locations.
// Postcondition: on success, all backups are committed. On failure, uncommitted backups remain and the caller
// can restore the previous outputs with restoreOutputBackups.
func generateOutputs(ctx context.Context, cfg *config.Config, cache *packageCache, backups []*outputBackup) error {
	gqlgenCfg, queryDocument, operationQueryDocuments, err := loadInputsAndBindTypes(ctx, cfg, cache)
	if err != nil {
		return err
	}

	endGenerateCode := perf.Region(ctx, "GenerateCode")
	prevalidated, err := plugins.GenerateCode(ctx, cfg, gqlgenCfg, cache.binder, queryDocument, operationQueryDocuments)
	endGenerateCode()
	if err != nil {
		return fmt.Errorf("failed to generate code: %w", err)
	}

	defer perf.Region(ctx, "finishOutputs")()

	// Remove a model file left without declarations when the usage filter excluded every type.
	if err := removePackageClauseOnlyModel(cfg, cache); err != nil {
		return err
	}

	// Do not adopt code that cannot be read as output (restore the previous outputs).
	if err := validateUncheckedOutputs(cfg, cache, prevalidated); err != nil {
		return err
	}

	if err := commitOutputBackups(backups); err != nil {
		return fmt.Errorf("failed to commit outputs: %w", err)
	}

	return nil
}

// loadInputsAndBindTypes loads the schema, parses/validates queries, and binds Go packages concurrently where independent,
// while preserving the deterministic error reporting order: schema load -> type binding -> query load.
func loadInputsAndBindTypes(
	ctx context.Context,
	cfg *config.Config,
	cache *packageCache,
) (*gqlgenconfig.Config, *ast.QueryDocument, []*ast.QueryDocument, error) {
	type parsedQueryResult struct {
		doc *ast.QueryDocument
		err error
	}
	parsedQueryCh := make(chan parsedQueryResult, 1)
	go func() {
		defer perf.Region(ctx, "queryparser.ParseFiles")()
		doc, pErr := queryparser.ParseQueryFiles(cfg.Query)
		parsedQueryCh <- parsedQueryResult{doc: doc, err: pErr}
	}()

	endLoadSchema := perf.Region(ctx, "loadSchema")
	schema, schemaErr := loadSchema(ctx, cfg)
	endLoadSchema()

	pq := <-parsedQueryCh
	if schemaErr != nil {
		return nil, nil, nil, fmt.Errorf("failed to load schema: %w", schemaErr)
	}

	// Overlap query validation with bindTypes' external go list subprocess wait.
	type validatedQueryResult struct {
		opDocs []*ast.QueryDocument
		err    error
	}
	validatedCh := make(chan validatedQueryResult, 1)
	if pq.err == nil {
		go func() {
			defer perf.Region(ctx, "queryparser.Load")()
			opDocs, vErr := queryparser.ValidateQueryDocument(schema, pq.doc)
			if vErr != nil {
				vErr = fmt.Errorf("build query document failed: %w", vErr)
			}
			validatedCh <- validatedQueryResult{opDocs: opDocs, err: vErr}
		}()
	} else {
		validatedCh <- validatedQueryResult{opDocs: nil, err: pq.err}
	}

	endBindTypes := perf.Region(ctx, "bindTypes")
	gqlgenCfg, bindErr := bindTypes(ctx, cfg, schema, cache)
	endBindTypes()

	vq := <-validatedCh
	if bindErr != nil {
		return nil, nil, nil, fmt.Errorf("failed to load schema: %w", bindErr)
	}
	if vq.err != nil {
		return nil, nil, nil, fmt.Errorf("failed to load query: %w", vq.err)
	}

	return gqlgenCfg, pq.doc, vq.opDocs, nil
}

// outputConfigs returns the output locations of the configured outputs (model, query, client). Outputs that are
// not specified are excluded.
func outputConfigs(cfg *config.Config) []*config.PackageConfig {
	outputs := make([]*config.PackageConfig, 0, 3)
	for _, output := range []*config.PackageConfig{&cfg.ModelGen, &cfg.QueryGen, &cfg.ClientGen} {
		if output.IsDefined() {
			outputs = append(outputs, output)
		}
	}

	return outputs
}

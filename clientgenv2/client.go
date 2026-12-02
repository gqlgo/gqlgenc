package clientgenv2

import (
	"fmt"
	"strings"

	"github.com/99designs/gqlgen/codegen/config"
	"github.com/99designs/gqlgen/plugin"

	gqlgencConfig "github.com/gqlgo/gqlgenc/config"
	"github.com/gqlgo/gqlgenc/parsequery"
	"github.com/gqlgo/gqlgenc/querydocument"

	"github.com/vektah/gqlparser/v2/ast"
)

var _ plugin.ConfigMutator = &Plugin{}

type Plugin struct {
	queryFilePaths          []string
	queryDocument           *ast.QueryDocument
	operationQueryDocuments []*ast.QueryDocument
	Client                  config.PackageConfig
	GenerateConfig          *gqlgencConfig.GenerateConfig

	// Response is where the response types are written. When it is not
	// defined they are written to the client output.
	Response config.PackageConfig
}

func New(queryDocument *ast.QueryDocument, operationQueryDocuments []*ast.QueryDocument, client config.PackageConfig, generateConfig *gqlgencConfig.GenerateConfig) *Plugin {
	if generateConfig == nil {
		generateConfig = new(gqlgencConfig.GenerateConfig)
	}
	return &Plugin{
		queryDocument:           queryDocument,
		operationQueryDocuments: operationQueryDocuments,
		Client:                  client,
		GenerateConfig:          generateConfig,
	}
}

func NewWithQueryDocument(queryFilePaths []string, client config.PackageConfig, generateConfig *gqlgencConfig.GenerateConfig) *Plugin {
	if generateConfig == nil {
		generateConfig = new(gqlgencConfig.GenerateConfig)
	}
	return &Plugin{
		queryFilePaths: queryFilePaths,
		Client:         client,
		GenerateConfig: generateConfig,
	}
}

func (p *Plugin) Name() string {
	return "clientgen"
}

func (p *Plugin) MutateConfig(cfg *config.Config) error {
	queryDocument := p.queryDocument
	if queryDocument == nil {
		querySources, err := parsequery.LoadQuerySources(p.queryFilePaths)
		if err != nil {
			return fmt.Errorf("load query sources failed: %w", err)
		}

		queryDocument, err = parsequery.ParseQueryDocuments(cfg.Schema, querySources)
		if err != nil {
			return fmt.Errorf(": %w", err)
		}
	}

	var err error

	if p.GenerateConfig.ShouldGenerateClient() {
		err = checkNoSubscription(queryDocument.Operations)
		if err != nil {
			return err
		}
	}

	operationQueryDocuments := p.operationQueryDocuments
	if operationQueryDocuments == nil {
		operationQueryDocuments, err = querydocument.QueryDocumentsByOperations(cfg.Schema, queryDocument.Operations)
		if err != nil {
			return fmt.Errorf(": %w", err)
		}
	}

	// テンプレートと情報ソースを元にコード生成
	// Generate code from template and document source
	sourceGenerator := NewSourceGenerator(cfg, p.Client, p.GenerateConfig)
	sourceGenerator.response = p.Response
	source := NewSource(cfg.Schema, queryDocument, sourceGenerator, p.GenerateConfig)

	fragments, err := source.Fragments()
	if err != nil {
		return fmt.Errorf("generating fragment failed: %w", err)
	}

	operationResponses, err := source.OperationResponses()
	if err != nil {
		return fmt.Errorf("generating operation response failed: %w", err)
	}

	operations, err := source.Operations(operationQueryDocuments)
	if err != nil {
		return fmt.Errorf("generating operation failed: %w", err)
	}

	if p.Response.IsDefined() {
		err = checkResponseOutput(cfg, p.Client, p.Response, responseTypeNames(fragments, operationResponses, source.ResponseSubTypes()))
		if err != nil {
			return err
		}
	}

	err = renderOutputs(cfg, fragments, operations, operationResponses, source.ResponseSubTypes(), p.GenerateConfig, p.Client, p.Response)
	if err != nil {
		return fmt.Errorf("template failed: %w", err)
	}

	return nil
}

// checkNoSubscription rejects subscription operations: a client method sends
// one HTTP POST and decodes one response, so it cannot receive the events of a
// subscription.
//
// Arguments:
//   - operations: the operations of the query files
//
// Returns:
//   - error: non-nil if an operation is a subscription; it names every such
//     operation with the position it is written at
//
// Preconditions:
//   - none
//
// Postconditions:
//   - operations is not changed
func checkNoSubscription(operations ast.OperationList) error {
	var subscriptions []string

	for _, operation := range operations {
		if operation.Operation != ast.Subscription {
			continue
		}

		subscription := operation.Name
		if position := operation.Position; position != nil && position.Src != nil {
			subscription = fmt.Sprintf("%s (%s:%d)", operation.Name, position.Src.Name, position.Line)
		}

		subscriptions = append(subscriptions, subscription)
	}

	if len(subscriptions) == 0 {
		return nil
	}

	return fmt.Errorf("subscription operations are not supported: %s; remove them from the query files, or set generate.client: false to generate only the types", strings.Join(subscriptions, ", "))
}

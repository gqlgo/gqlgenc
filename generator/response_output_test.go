package generator_test

import (
	"context"
	"fmt"
	"os"
	"path/filepath"

	"golang.org/x/tools/go/packages"

	"github.com/gqlgo/gqlgenc/generator"
)

// TestGenerator_responseOutputIsPreserved verifies that the response output
// takes part in the backup: a failed run puts the previous file back, like
// the client and the models.
func (s *Suite) TestGenerator_responseOutputIsPreserved() {
	dir := s.copyFixture("response_package")

	cfg := s.loadConfig()
	s.Require().NoError(generator.Generate(context.Background(), cfg))

	outputPaths := []string{cfg.Client.Filename, cfg.Response.Filename, cfg.Model.Filename}

	outputsBefore := make([]string, 0, len(outputPaths))
	for _, outputPath := range outputPaths {
		outputsBefore = append(outputsBefore, s.readFile(outputPath))
	}

	s.Require().NoError(os.WriteFile(filepath.Join("queries", "query.graphql"), []byte("query GetOrder {\n"), 0o644))

	err := generator.Generate(context.Background(), s.loadConfig())
	s.Require().ErrorContains(err, "query.graphql")

	for i, outputPath := range outputPaths {
		s.Equal(outputsBefore[i], s.readFile(outputPath), outputPath)
	}

	s.Require().NoError(assertNoOutputBackup(dir))
}

// TestGenerator_responseTypeAlreadyDeclared verifies that a response type whose
// name the package of the response output already declares is reported, and
// that the previous outputs are put back.
func (s *Suite) TestGenerator_responseTypeAlreadyDeclared() {
	dir := s.copyFixture("response_package")

	cfg := s.loadConfig()
	s.Require().NoError(generator.Generate(context.Background(), cfg))

	responseBefore := s.readFile(cfg.Response.Filename)
	clientBefore := s.readFile(cfg.Client.Filename)

	handWritten := filepath.Join(filepath.Dir(cfg.Response.Filename), "money.go")
	s.Require().NoError(os.WriteFile(handWritten, []byte("package domain\n\ntype MoneyFragment struct{}\n\ntype GetOrder struct{}\n"), 0o644))

	err := generator.Generate(context.Background(), s.loadConfig())
	s.Require().ErrorContains(err, "config.response")
	s.Require().ErrorContains(err, "already declares")
	s.Require().ErrorContains(err, "MoneyFragment (")
	s.Require().ErrorContains(err, "GetOrder (")
	s.Require().ErrorContains(err, "money.go")

	s.Equal(responseBefore, s.readFile(cfg.Response.Filename))
	s.Equal(clientBefore, s.readFile(cfg.Client.Filename))
	s.Require().NoError(assertNoOutputBackup(dir))
}

// TestGenerator_responsePackageImportsClient verifies that a response output
// in a package that imports the client package is reported as an import cycle,
// with the chain of imports, and that the previous outputs are put back.
func (s *Suite) TestGenerator_responsePackageImportsClient() {
	dir := s.copyFixture("response_package")

	cfg := s.loadConfig()
	s.Require().NoError(generator.Generate(context.Background(), cfg))

	responseBefore := s.readFile(cfg.Response.Filename)
	clientBefore := s.readFile(cfg.Client.Filename)

	clientImportPath := cfg.Client.ImportPath()
	responseImportPath := cfg.Response.ImportPath()
	middleImportPath := responseImportPath + "/middle"

	// domain -> domain/middle -> client
	middleDir := filepath.Join(filepath.Dir(cfg.Response.Filename), "middle")
	s.Require().NoError(os.MkdirAll(middleDir, 0o755))
	s.Require().NoError(os.WriteFile(
		filepath.Join(middleDir, "middle.go"),
		fmt.Appendf(nil, "package middle\n\nimport %q\n\ntype Client = client.Client\n", clientImportPath),
		0o644,
	))
	s.Require().NoError(os.WriteFile(
		filepath.Join(filepath.Dir(cfg.Response.Filename), "uses_client.go"),
		fmt.Appendf(nil, "package domain\n\nimport %q\n\ntype Client = middle.Client\n", middleImportPath),
		0o644,
	))

	err := generator.Generate(context.Background(), s.loadConfig())
	s.Require().ErrorContains(err, "config.response")
	s.Require().ErrorContains(err, responseImportPath+" -> "+middleImportPath+" -> "+clientImportPath)

	s.Equal(responseBefore, s.readFile(cfg.Response.Filename))
	s.Equal(clientBefore, s.readFile(cfg.Client.Filename))
	s.Require().NoError(assertNoOutputBackup(dir))
}

// TestGenerator_responsePackageUsesResponseTypes verifies the reason for a
// response output: code written by hand in its package takes the response
// types, and generating again works although that code does not compile while
// the response output is moved aside.
func (s *Suite) TestGenerator_responsePackageUsesResponseTypes() {
	dir := s.copyFixture("response_package")

	cfg := s.loadConfig()
	s.Require().NoError(generator.Generate(context.Background(), cfg))

	responseBefore := s.readFile(cfg.Response.Filename)
	clientBefore := s.readFile(cfg.Client.Filename)

	handWritten := `package domain

// Subtotal is the subtotal of an order, taken from the generated fragment.
type Subtotal struct {
	Amount       int
	CurrencyCode CurrencyCode
}

func NewSubtotal(order *OrderCalculatedFragment) Subtotal {
	return Subtotal{
		Amount:       order.GetSubtotal().GetAmount(),
		CurrencyCode: *order.GetSubtotal().GetCurrencyCode(),
	}
}
`
	s.Require().NoError(os.WriteFile(filepath.Join(filepath.Dir(cfg.Response.Filename), "subtotal.go"), []byte(handWritten), 0o644))

	s.Require().NoError(generator.Generate(context.Background(), s.loadConfig()))

	s.Equal(responseBefore, s.readFile(cfg.Response.Filename))
	s.Equal(clientBefore, s.readFile(cfg.Client.Filename))
	s.Require().NoError(assertNoOutputBackup(dir))

	pkgs, err := packages.Load(&packages.Config{Mode: packages.NeedTypes}, "./"+actual+"/...")
	s.Require().NoError(err)
	s.Require().Len(pkgs, 2)

	for _, pkg := range pkgs {
		s.Require().Empty(pkg.Errors, pkg.PkgPath)
	}
}

package clientv2

import (
	"context"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/99designs/gqlgen/graphql"
	"github.com/99designs/gqlgen/graphql/handler"
	"github.com/99designs/gqlgen/graphql/handler/transport"

	"github.com/vektah/gqlparser/v2"
	"github.com/vektah/gqlparser/v2/ast"
)

const uploadServerSchema = `
scalar Upload

input ProductImageInput {
	order: Int!
	image: Upload!
}

input ProductInput {
	title: String!
	preview: Upload!
	manual: Upload
	images: [ProductImageInput!]
}

type Query {
	ok: Boolean
}

type Mutation {
	createProduct(input: ProductInput!, files: [Upload!]): Boolean
}
`

// uploadServerSchemaExecutor is a gqlgen executable schema that reads every upload of the
// variables of an operation the way a generated resolver does, with graphql.UnmarshalUpload.
type uploadServerSchemaExecutor struct {
	schema *ast.Schema

	mu sync.Mutex
	// receivedFileContents is the content of each upload of the last operation, by its place in the variables.
	receivedFileContents map[string]string
}

func (e *uploadServerSchemaExecutor) Schema() *ast.Schema {
	return e.schema
}

func (e *uploadServerSchemaExecutor) Complexity(context.Context, string, string, int, map[string]any) (int, bool) {
	return 0, false
}

func (e *uploadServerSchemaExecutor) Exec(ctx context.Context) graphql.ResponseHandler {
	variables := graphql.GetOperationContext(ctx).Variables

	return graphql.OneShot(func() *graphql.Response {
		receivedFileContents := map[string]string{}

		err := readUploads(variables, receivedFileContents)
		if err != nil {
			return graphql.ErrorResponse(ctx, "%s", err.Error())
		}

		e.mu.Lock()
		e.receivedFileContents = receivedFileContents
		e.mu.Unlock()

		return &graphql.Response{Data: []byte(`{"createProduct":true}`)}
	}())
}

// readUploads reads the uploads of the variables of a createProduct mutation.
//
// Arguments:
//   - variables: the variables of the operation, after the multipart transport put the files in
//   - receivedFileContents: receives the content of each upload, by its place in the variables
//
// Returns:
//   - error: non-nil if a value at the place of an Upload is not a graphql.Upload, as
//     graphql.UnmarshalUpload reports it, or if a file cannot be read
//
// Preconditions:
//   - variables has the shape of the variables input and files of uploadServerSchema
//
// Postconditions:
//   - a null upload is not added to receivedFileContents
func readUploads(variables map[string]any, receivedFileContents map[string]string) error {
	readUpload := func(place string, value any) error {
		if value == nil {
			return nil
		}

		upload, err := graphql.UnmarshalUpload(value)
		if err != nil {
			return fmt.Errorf("%s: %w", place, err)
		}

		content, err := io.ReadAll(upload.File)
		if err != nil {
			return fmt.Errorf("%s: %w", place, err)
		}

		receivedFileContents[place] = upload.Filename + ":" + string(content)

		return nil
	}

	if files, ok := variables["files"].([]any); ok {
		for fileIndex, file := range files {
			err := readUpload(fmt.Sprintf("files.%d", fileIndex), file)
			if err != nil {
				return err
			}
		}
	}

	input, ok := variables["input"].(map[string]any)
	if !ok {
		return nil
	}

	for _, fieldName := range []string{"preview", "manual"} {
		err := readUpload("input."+fieldName, input[fieldName])
		if err != nil {
			return err
		}
	}

	images, _ := input["images"].([]any)
	for imageIndex, image := range images {
		imageInput, ok := image.(map[string]any)
		if !ok {
			return fmt.Errorf("input.images.%d: %T is not an input object", imageIndex, image)
		}

		err := readUpload(fmt.Sprintf("input.images.%d.image", imageIndex), imageInput["image"])
		if err != nil {
			return err
		}
	}

	return nil
}

// TestClientPostUploadsToGqlgenServer sends uploads through the multipart transport of a gqlgen
// server and verifies that the server finds a graphql.Upload at every place of the variables.
func TestClientPostUploadsToGqlgenServer(t *testing.T) {
	t.Parallel()

	executor := &uploadServerSchemaExecutor{
		schema: gqlparser.MustLoadSchema(&ast.Source{Name: "schema.graphql", Input: uploadServerSchema}),
	}

	gqlgenServer := handler.New(executor)
	gqlgenServer.AddTransport(transport.POST{})
	gqlgenServer.AddTransport(transport.MultipartForm{})

	httpServer := httptest.NewServer(gqlgenServer)
	t.Cleanup(httpServer.Close)

	newUpload := func(content string) graphql.Upload {
		return graphql.Upload{Filename: content + ".txt", File: strings.NewReader(content)}
	}

	manual := newUpload("manual")
	vars := map[string]any{
		"input": productInput{
			Title:   "title",
			Preview: newUpload("preview"),
			Manual:  &manual,
			Images: []*productImageInput{
				{Order: 1, Image: newUpload("first")},
				{Order: 2, Image: newUpload("second")},
			},
		},
		"files": []graphql.Upload{newUpload("loose")},
	}

	const query = `mutation CreateProduct($input: ProductInput!, $files: [Upload!]) { createProduct(input: $input, files: $files) }`

	client := NewClient(http.DefaultClient, httpServer.URL, nil)

	var res struct {
		CreateProduct bool `json:"createProduct"`
	}

	// Twice: the files are left where they were, so the same variables can be sent again.
	for range 2 {
		err := client.Post(context.Background(), "CreateProduct", query, &res, vars)
		require.NoError(t, err)
		require.True(t, res.CreateProduct)

		executor.mu.Lock()
		receivedFileContents := executor.receivedFileContents
		executor.mu.Unlock()

		require.Equal(t, map[string]string{
			"files.0":              "loose.txt:loose",
			"input.preview":        "preview.txt:preview",
			"input.manual":         "manual.txt:manual",
			"input.images.0.image": "first.txt:first",
			"input.images.1.image": "second.txt:second",
		}, receivedFileContents)
	}
}

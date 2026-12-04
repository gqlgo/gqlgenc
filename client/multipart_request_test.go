package client

import (
	"encoding/json/jsontext"
	json "encoding/json/v2"
	"io"
	"net/textproto"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/google/go-cmp/cmp"
	"github.com/google/go-cmp/cmp/cmpopts"

	"github.com/99designs/gqlgen/graphql"
)

// newUpload creates a temporary file for tests and returns a graphql.Upload.
func newUpload(t *testing.T, name, content string) graphql.Upload {
	t.Helper()

	path := filepath.Join(t.TempDir(), name)
	if err := os.WriteFile(path, []byte(content), 0o600); err != nil {
		t.Fatal(err)
	}

	file, err := os.Open(path)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { file.Close() })

	return graphql.Upload{
		File:     file,
		Filename: name,
		Size:     int64(len(content)),
	}
}

func TestNewPostRequestUpload(t *testing.T) {
	type args struct {
		operationName  string
		query          string
		variables      func(t *testing.T) any
		marshalOptions []json.Options
	}

	type want struct {
		multipart          bool
		operationsContains []string
		mapping            map[string][]string
		files              map[string]string
		partHeaders        map[string]textproto.MIMEHeader
		bodyContains       []string
		err                error
	}

	tests := []struct {
		name string
		args args
		want want
	}{
		{
			// A single file is sent as multipart/form-data
			name: "uploads a single file",
			args: args{
				operationName: "UploadFile",
				query:         "mutation UploadFile($file: Upload!) { uploadFile(file: $file) }",
				variables: func(t *testing.T) any {
					t.Helper()
					return map[string]any{
						"file": newUpload(t, "test.txt", "test content"),
					}
				},
			},
			want: want{
				multipart:          true,
				operationsContains: []string{`"file":null`},
				mapping: map[string][]string{
					"0": {"variables.file"},
				},
				files: map[string]string{
					"0": "test content",
				},
			},
		},
		{
			// Even with typed struct variables, an Upload inside a nested input is detected
			name: "uploads inside a nested input of a typed struct",
			args: args{
				operationName: "UploadAvatar",
				query:         "mutation UploadAvatar($input: AvatarInput!) { uploadAvatar(input: $input) }",
				variables: func(t *testing.T) any {
					t.Helper()
					type avatarInput struct {
						Name string          `json:"name"`
						File *graphql.Upload `json:"file"`
					}
					type vars struct {
						Input avatarInput `json:"input"`
					}
					upload := newUpload(t, "avatar.png", "image bytes")
					return vars{
						Input: avatarInput{
							Name: "icon",
							File: &upload,
						},
					}
				},
			},
			want: want{
				multipart:          true,
				operationsContains: []string{`"name":"icon"`, `"file":null`},
				mapping: map[string][]string{
					"0": {"variables.input.file"},
				},
				files: map[string]string{
					"0": "image bytes",
				},
			},
		},
		{
			// Uploads nested in an array of structs are also collected (gqlgo/gqlgenc#292).
			// A top-level Upload (preview) and per-element Uploads (images.N.image) are mixed.
			name: "uploads nested in an array of structs",
			args: args{
				operationName: "CreateProduct",
				query:         "mutation CreateProduct($input: NewProductInput!) { createProduct(input: $input) }",
				variables: func(t *testing.T) any {
					t.Helper()
					type productImageInput struct {
						Order int             `json:"order"`
						Image *graphql.Upload `json:"image"`
					}
					type newProductInput struct {
						Title   string               `json:"title"`
						Preview *graphql.Upload      `json:"preview"`
						Images  []*productImageInput `json:"images"`
					}
					type vars struct {
						Input newProductInput `json:"input"`
					}
					preview := newUpload(t, "preview.png", "preview bytes")
					first := newUpload(t, "first.png", "first image")
					second := newUpload(t, "second.png", "second image")
					return vars{
						Input: newProductInput{
							Title:   "Product",
							Preview: &preview,
							Images: []*productImageInput{
								{Order: 1, Image: &first},
								{Order: 2, Image: &second},
							},
						},
					}
				},
			},
			want: want{
				multipart:          true,
				operationsContains: []string{`"title":"Product"`, `"preview":null`, `"image":null`, `"order":1`, `"order":2`},
				mapping: map[string][]string{
					"0": {"variables.input.preview"},
					"1": {"variables.input.images.0.image"},
					"2": {"variables.input.images.1.image"},
				},
				files: map[string]string{
					"0": "preview bytes",
					"1": "first image",
					"2": "second image",
				},
			},
		},
		{
			// Multiple files are collected per list element
			name: "uploads multiple files",
			args: args{
				operationName: "UploadFiles",
				query:         "mutation UploadFiles($files: [Upload!]!) { uploadFiles(files: $files) }",
				variables: func(t *testing.T) any {
					t.Helper()
					first := newUpload(t, "test.txt", "test content")
					second := newUpload(t, "test2.txt", "another test content")
					return map[string]any{
						"files": []*graphql.Upload{&first, &second},
					}
				},
			},
			want: want{
				multipart:          true,
				operationsContains: []string{`"files":[null,null]`},
				mapping: map[string][]string{
					"0": {"variables.files.0"},
					"1": {"variables.files.1"},
				},
				files: map[string]string{
					"0": "test content",
					"1": "another test content",
				},
			},
		},
		{
			// Variables without an Upload become a plain JSON request
			name: "a JSON request when there is no Upload",
			args: args{
				operationName: "TestQuery",
				query:         "query TestQuery { test }",
				variables: func(t *testing.T) any {
					t.Helper()
					return map[string]any{}
				},
			},
			want: want{
				multipart:    false,
				bodyContains: []string{`"operationName":"TestQuery"`},
			},
		},
		{
			// A nil *graphql.Upload is sent as null and does not make the request multipart
			name: "a nil Upload pointer gives a JSON request",
			args: args{
				operationName: "UploadFile",
				query:         "mutation UploadFile($file: Upload) { uploadFile(file: $file) }",
				variables: func(t *testing.T) any {
					t.Helper()
					return map[string]any{
						"file": (*graphql.Upload)(nil),
					}
				},
			},
			want: want{
				multipart:    false,
				bodyContains: []string{`"file":null`},
			},
		},
		{
			// An empty file list does not make the request multipart
			name: "an empty file list gives a JSON request",
			args: args{
				operationName: "UploadFiles",
				query:         "mutation UploadFiles($files: [Upload!]) { uploadFiles(files: $files) }",
				variables: func(t *testing.T) any {
					t.Helper()
					return map[string]any{
						"files": []*graphql.Upload{},
					}
				},
			},
			want: want{
				multipart:    false,
				bodyContains: []string{`"files":[]`},
			},
		},
		{
			// The Upload inside graphql.Omittable[*graphql.Upload], generated for nullable Upload variables, is
			// also sent as a file part. Omittable has only the v1 MarshalJSON, so unless the inner value goes
			// through the marshaler it is sent as the JSON {"File":{},...}.
			name: "uploads an Upload pointer wrapped in Omittable",
			args: args{
				operationName: "UploadFile",
				query:         "mutation UploadFile($file: Upload) { uploadFile(file: $file) }",
				variables: func(t *testing.T) any {
					t.Helper()
					type vars struct {
						File graphql.Omittable[*graphql.Upload] `json:"file,omitzero"`
					}
					upload := newUpload(t, "test.txt", "test content")
					return vars{File: graphql.OmittableOf(&upload)}
				},
			},
			want: want{
				multipart:          true,
				operationsContains: []string{`"file":null`},
				mapping: map[string][]string{
					"0": {"variables.file"},
				},
				files: map[string]string{
					"0": "test content",
				},
			},
		},
		{
			// An Upload wrapped in Omittable in a nested input is also collected with its position
			name: "uploads an Upload wrapped in Omittable in a nested input",
			args: args{
				operationName: "UploadAvatar",
				query:         "mutation UploadAvatar($input: AvatarInput!) { uploadAvatar(input: $input) }",
				variables: func(t *testing.T) any {
					t.Helper()
					type avatarInput struct {
						Name graphql.Omittable[*string]        `json:"name,omitzero"`
						File graphql.Omittable[graphql.Upload] `json:"file,omitzero"`
					}
					type vars struct {
						Input avatarInput `json:"input"`
					}
					name := "icon"
					return vars{
						Input: avatarInput{
							Name: graphql.OmittableOf(&name),
							File: graphql.OmittableOf(newUpload(t, "avatar.png", "image bytes")),
						},
					}
				},
			},
			want: want{
				multipart:          true,
				operationsContains: []string{`"name":"icon"`, `"file":null`},
				mapping: map[string][]string{
					"0": {"variables.input.file"},
				},
				files: map[string]string{
					"0": "image bytes",
				},
			},
		},
		{
			// An Omittable set to nil is sent as null and does not make the request multipart
			name: "an Omittable Upload set to nil gives a JSON request",
			args: args{
				operationName: "UploadFile",
				query:         "mutation UploadFile($file: Upload) { uploadFile(file: $file) }",
				variables: func(t *testing.T) any {
					t.Helper()
					type vars struct {
						File graphql.Omittable[*graphql.Upload] `json:"file,omitzero"`
					}
					return vars{File: graphql.OmittableOf[*graphql.Upload](nil)}
				},
			},
			want: want{
				multipart:    false,
				bodyContains: []string{`"variables":{"file":null}`},
			},
		},
		{
			// An Omittable with no value set is omitted by omitzero and does not make the request multipart.
			// variables becomes an empty object, so variables itself is omitted.
			name: "omits an Omittable Upload with no value set",
			args: args{
				operationName: "UploadFile",
				query:         "mutation UploadFile($file: Upload) { uploadFile(file: $file) }",
				variables: func(t *testing.T) any {
					t.Helper()
					type vars struct {
						File graphql.Omittable[*graphql.Upload] `json:"file,omitzero"`
					}
					return vars{}
				},
			},
			want: want{
				multipart:    false,
				bodyContains: []string{`"operationName":"UploadFile"}`},
			},
		},
		{
			// An Upload whose File is nil (a required Upload! variable left unset) is an error.
			// Reading a nil File in the goroutine writing the body would crash the whole process with a panic.
			name: "an Upload with a nil File is an error",
			args: args{
				operationName: "UploadFile",
				query:         "mutation UploadFile($file: Upload!) { uploadFile(file: $file) }",
				variables: func(t *testing.T) any {
					t.Helper()
					type vars struct {
						File graphql.Upload `json:"file"`
					}
					return vars{}
				},
			},
			want: want{
				err: errUploadWithoutFile,
			},
		},
		{
			// A newline in ContentType breaks the boundary between the part's headers and body, so it is an error
			name: "an Upload with a newline in ContentType is an error",
			args: args{
				operationName: "UploadFile",
				query:         "mutation UploadFile($file: Upload!) { uploadFile(file: $file) }",
				variables: func(t *testing.T) any {
					t.Helper()
					upload := newUpload(t, "test.txt", "test content")
					upload.ContentType = "text/plain\r\nX-Injected: 1"
					return map[string]any{"file": upload}
				},
			},
			want: want{
				err: errUploadContentTypeLineBreak,
			},
		},
		{
			// " and \ in the file name are escaped, and CR and LF become %0D and %0A (the same as mime/multipart's
			// CreateFormFile). Written as is, a newline would make the receiver read what follows the file name as
			// part headers (X-Injected) and body.
			name: "escapes quotes and newlines in the file name",
			args: args{
				operationName: "UploadFile",
				query:         "mutation UploadFile($file: Upload!) { uploadFile(file: $file) }",
				variables: func(t *testing.T) any {
					t.Helper()
					upload := newUpload(t, "test.txt", "test content")
					upload.Filename = "a.txt\"\r\nX-Injected: 1\r\n\r\nbody"
					upload.ContentType = "text/plain"
					return map[string]any{"file": upload}
				},
			},
			want: want{
				multipart:          true,
				operationsContains: []string{`"file":null`},
				mapping: map[string][]string{
					"0": {"variables.file"},
				},
				files: map[string]string{
					"0": "test content",
				},
				partHeaders: map[string]textproto.MIMEHeader{
					"0": {
						"Content-Disposition": {`form-data; name="0"; filename="a.txt\"%0D%0AX-Injected: 1%0D%0A%0D%0Abody"`},
						"Content-Type":        {"text/plain"},
					},
				},
			},
		},
		{
			// A caller's marshaler (from MarshalOptions) is joined with gqlgenc's: it encodes the types it
			// handles, and an Upload still becomes a file part
			name: "uploads a file and encodes the variables with a marshaler passed with MarshalOptions",
			args: args{
				operationName: "UploadFiles",
				query:         "mutation UploadFiles($ids: [ID!], $file: Upload!) { uploadFiles(ids: $ids, file: $file) }",
				variables: func(t *testing.T) any {
					t.Helper()
					return map[string]any{
						"ids":  []string{"1", "2"},
						"file": newUpload(t, "test.txt", "test content"),
					}
				},
				marshalOptions: []json.Options{
					json.WithMarshalers(json.MarshalToFunc(func(enc *jsontext.Encoder, ids []string) error {
						return enc.WriteToken(jsontext.Int(int64(len(ids))))
					})),
				},
			},
			want: want{
				multipart:          true,
				operationsContains: []string{`"file":null`, `"ids":2`},
				mapping: map[string][]string{
					"0": {"variables.file"},
				},
				files: map[string]string{
					"0": "test content",
				},
			},
		},
		{
			// MarshalOptions apply to a request without files too
			name: "sends a nil slice as null with MarshalOptions",
			args: args{
				operationName: "DeleteTags",
				query:         "mutation DeleteTags($ids: [ID!]) { deleteTags(ids: $ids) }",
				variables: func(t *testing.T) any {
					t.Helper()
					return map[string]any{"ids": []string(nil)}
				},
				marshalOptions: []json.Options{json.FormatNilSliceAsNull(true)},
			},
			want: want{
				bodyContains: []string{`"variables":{"ids":null}`},
			},
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			// Vars is any so that the cases can use variables of different types
			op := Operation[Mutation, any, struct{}]{Name: tt.args.operationName, Document: tt.args.query}
			got, err := newPostRequest(t.Context(), "http://example.com/graphql", op, tt.args.variables(t), tt.args.marshalOptions...)
			if diff := cmp.Diff(tt.want.err, err, cmpopts.EquateErrors()); diff != "" {
				t.Fatalf("newPostRequest() error diff(-want +got): %s", diff)
			}
			if tt.want.err != nil {
				return
			}

			if !tt.want.multipart {
				if ct := got.Header.Get("Content-Type"); ct != "application/json;charset=utf-8" {
					t.Errorf("Content-Type = %q, want application/json", ct)
				}

				body, err := io.ReadAll(got.Body)
				if err != nil {
					t.Fatalf("failed to read body: %v", err)
				}

				for _, contains := range tt.want.bodyContains {
					if !strings.Contains(string(body), contains) {
						t.Errorf("body does not contain %q: %s", contains, body)
					}
				}

				return
			}

			if ct := got.Header.Get("Content-Type"); !strings.Contains(ct, "multipart/form-data") {
				t.Errorf("Content-Type = %q, want to contain multipart/form-data", ct)
			}

			if err := got.ParseMultipartForm(1 << 20); err != nil {
				t.Fatalf("ParseMultipartForm() error = %v", err)
			}

			// Check the operations field
			operations := got.MultipartForm.Value["operations"]
			if len(operations) != 1 {
				t.Fatalf("operations field count = %d, want 1", len(operations))
			}
			for _, contains := range tt.want.operationsContains {
				if !strings.Contains(operations[0], contains) {
					t.Errorf("operations does not contain %q: %s", contains, operations[0])
				}
			}

			// Check the map field
			mapValues := got.MultipartForm.Value["map"]
			if len(mapValues) != 1 {
				t.Fatalf("map field count = %d, want 1", len(mapValues))
			}
			var mapping map[string][]string
			if err := json.Unmarshal([]byte(mapValues[0]), &mapping); err != nil {
				t.Fatalf("failed to unmarshal map field: %v", err)
			}
			if diff := cmp.Diff(tt.want.mapping, mapping); diff != "" {
				t.Errorf("map field diff(-want +got): %s", diff)
			}

			// Check the file parts
			if len(got.MultipartForm.File) != len(tt.want.files) {
				t.Errorf("file count = %d, want %d", len(got.MultipartForm.File), len(tt.want.files))
			}
			for fieldName, wantContent := range tt.want.files {
				headers := got.MultipartForm.File[fieldName]
				if len(headers) != 1 {
					t.Errorf("file field %q count = %d, want 1", fieldName, len(headers))
					continue
				}

				file, err := headers[0].Open()
				if err != nil {
					t.Fatalf("failed to open file part %q: %v", fieldName, err)
				}
				content, err := io.ReadAll(file)
				file.Close()
				if err != nil {
					t.Fatalf("failed to read file part %q: %v", fieldName, err)
				}

				if diff := cmp.Diff(wantContent, string(content)); diff != "" {
					t.Errorf("file %q content diff(-want +got): %s", fieldName, diff)
				}

				if wantHeader, ok := tt.want.partHeaders[fieldName]; ok {
					if diff := cmp.Diff(wantHeader, headers[0].Header); diff != "" {
						t.Errorf("file %q header diff(-want +got): %s", fieldName, diff)
					}
				}
			}
		})
	}
}

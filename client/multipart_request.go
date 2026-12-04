package client

import (
	"context"
	"encoding/json/jsontext"
	json "encoding/json/v2"
	"errors"
	"fmt"
	"io"
	"mime/multipart"
	"net/http"
	"net/textproto"
	"reflect"
	"strconv"
	"strings"

	"github.com/99designs/gqlgen/graphql"
)

var (
	// errUploadWithoutFile means an attempt to send a graphql.Upload whose File is nil.
	// Required Upload! variables are generated as value types, so this can happen with a zero value left unset.
	errUploadWithoutFile = errors.New("graphql.Upload has a nil File")
	// errUploadContentTypeLineBreak means the ContentType of a graphql.Upload contains a line break.
	// Writing it into the part header as is would break the boundary between the header and the body.
	errUploadContentTypeLineBreak = errors.New("graphql.Upload ContentType contains a line break")
)

// uploadCollector collects the graphql.Upload values encountered while encoding variables.
// It writes JSON null at each value's position and records the file and its JSON path for building the
// multipart request.
type uploadCollector struct {
	files []graphql.Upload
	paths []string
}

// marshalers returns the json/v2 marshalers that capture graphql.Upload and *graphql.Upload.
// Uploads inside nested input objects and lists are also collected together with the position where they
// appear during encoding (the StackPointer of jsontext.Encoder). Uploads inside the graphql.Omittable[T]
// generated for nullable variables and input fields are collected too.
func (c *uploadCollector) marshalers() *json.Marshalers {
	return json.JoinMarshalers(
		json.MarshalToFunc(func(enc *jsontext.Encoder, upload graphql.Upload) error {
			return c.collect(enc, upload)
		}),
		json.MarshalToFunc(func(enc *jsontext.Encoder, upload *graphql.Upload) error {
			if upload == nil {
				if err := enc.WriteToken(jsontext.Null); err != nil {
					return fmt.Errorf("write null: %w", err)
				}
				return nil
			}
			return c.collect(enc, *upload)
		}),
		json.MarshalToFunc(marshalOmittable),
	)
}

// collect writes JSON null at the Upload's position and records the file and its position. The position is
// the JSON Pointer (e.g. /variables/input/file) converted to the path notation of
// graphql-multipart-request-spec (e.g. variables.input.file). An Upload whose File is nil or whose ContentType
// contains a line break is an error.
func (c *uploadCollector) collect(enc *jsontext.Encoder, upload graphql.Upload) error {
	if upload.File == nil {
		return errUploadWithoutFile
	}
	if strings.ContainsAny(upload.ContentType, "\r\n") {
		return fmt.Errorf("%w: %q", errUploadContentTypeLineBreak, upload.ContentType)
	}

	if err := enc.WriteToken(jsontext.Null); err != nil {
		return fmt.Errorf("write null: %w", err)
	}

	c.files = append(c.files, upload)
	c.paths = append(c.paths, strings.ReplaceAll(strings.TrimPrefix(string(enc.StackPointer()), "/"), "/", "."))

	return nil
}

// omittable is an interface for capturing graphql.Omittable[T] regardless of T.
// It lists only methods without type parameters; marshalOmittable checks by type whether a value is an Omittable.
type omittable interface {
	IsSet() bool
}

// omittablePkgPath and omittableTypePrefix are the package path and the type name prefix used to recognize
// graphql.Omittable[T] types.
const (
	omittablePkgPath    = "github.com/99designs/gqlgen/graphql"
	omittableTypePrefix = "Omittable["
)

// marshalOmittable encodes the value inside a graphql.Omittable[T] with the same options as the caller
// (including the Upload marshalers). Omittable has only the encoding/json (v1) MarshalJSON, so leaving it to that
// would keep the json/v2 marshalers from reaching an Upload inside, and it would not become a file part.
// An Omittable with no value set is encoded as null, the same as Omittable.MarshalJSON.
// For types other than graphql.Omittable[T], it returns errors.ErrUnsupported and leaves them to normal encoding.
func marshalOmittable(enc *jsontext.Encoder, o omittable) error {
	// For marshalers of interface types, json/v2 always passes a pointer to the value.
	value := reflect.Indirect(reflect.ValueOf(o))
	if value.Type().PkgPath() != omittablePkgPath || !strings.HasPrefix(value.Type().Name(), omittableTypePrefix) {
		return errors.ErrUnsupported
	}

	if !o.IsSet() {
		if err := enc.WriteToken(jsontext.Null); err != nil {
			return fmt.Errorf("write null: %w", err)
		}
		return nil
	}

	inner := value.MethodByName("Value").Call(nil)[0].Interface()
	if err := json.MarshalEncode(enc, inner); err != nil {
		return fmt.Errorf("encode omittable value: %w", err)
	}

	return nil
}

// newMultipartRequest builds a multipart/form-data request following graphql-multipart-request-spec.
// The body is streamed through io.Pipe, so file contents are sent without buffering them in memory. An error
// while writing propagates to the sender through io.Pipe, and the request fails with that error.
// https://github.com/jaydenseric/graphql-multipart-request-spec
// https://gqlgen.com/reference/file-upload/
func newMultipartRequest(ctx context.Context, endpoint string, operations []byte, uploads *uploadCollector) (*http.Request, error) {
	pr, pw := io.Pipe()
	writer := multipart.NewWriter(pw)
	contentType := writer.FormDataContentType()

	go func() {
		if err := writeMultipartBody(writer, operations, uploads); err != nil {
			_ = pw.CloseWithError(err)
			return
		}
		if err := writer.Close(); err != nil {
			_ = pw.CloseWithError(fmt.Errorf("close multipart writer: %w", err))
			return
		}
		pw.Close()
	}()

	req, err := http.NewRequestWithContext(ctx, http.MethodPost, endpoint, pr)
	if err != nil {
		return nil, fmt.Errorf("create request struct failed: %w", err)
	}

	req.Header = http.Header{
		headerContentType: []string{contentType},
		headerAccept:      acceptHeaderValues(),
	}

	return req, nil
}

// writeMultipartBody writes the operations, map, and file parts to the multipart writer.
func writeMultipartBody(writer *multipart.Writer, operations []byte, uploads *uploadCollector) error {
	operationsWriter, err := writer.CreateFormField("operations")
	if err != nil {
		return fmt.Errorf("create form field operations: %w", err)
	}
	if _, err := operationsWriter.Write(operations); err != nil {
		return fmt.Errorf("write operations: %w", err)
	}

	mapping := make(map[string][]string, len(uploads.paths))
	for i, path := range uploads.paths {
		mapping[strconv.Itoa(i)] = []string{path}
	}

	mapWriter, err := writer.CreateFormField("map")
	if err != nil {
		return fmt.Errorf("create form field map: %w", err)
	}
	if err := json.MarshalWrite(mapWriter, mapping); err != nil {
		return fmt.Errorf("encode map: %w", err)
	}

	for i, upload := range uploads.files {
		part, err := writer.CreatePart(filePartHeader(strconv.Itoa(i), upload))
		if err != nil {
			return fmt.Errorf("create form file %d: %w", i, err)
		}
		if _, err := io.Copy(part, upload.File); err != nil {
			return fmt.Errorf("copy file %d: %w", i, err)
		}
	}

	return nil
}

// filePartHeader builds the MIME header of a file part. It uses Upload.ContentType if set and falls back to
// application/octet-stream otherwise. As with mime/multipart's CreateFormFile, Content-Disposition escapes " and \
// with \ and turns CR and LF into %0D and %0A (so a line break in the file name cannot inject headers).
func filePartHeader(fieldName string, upload graphql.Upload) textproto.MIMEHeader {
	contentType := upload.ContentType
	if contentType == "" {
		contentType = "application/octet-stream"
	}

	header := textproto.MIMEHeader{}
	header.Set("Content-Disposition", multipart.FileContentDisposition(fieldName, upload.Filename))
	header.Set("Content-Type", contentType)

	return header
}

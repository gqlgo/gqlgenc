package client

import (
	"encoding/json/jsontext"
	json "encoding/json/v2"
	"testing"

	"github.com/google/go-cmp/cmp"
	"github.com/google/go-cmp/cmp/cmpopts"
)

func TestMergeJSONObject(t *testing.T) {
	t.Parallel()

	type fields struct {
		dstJSON string
	}

	type args struct {
		v any
	}

	type want struct {
		dst map[string]string
		err error
	}

	tests := []struct {
		name   string
		fields fields
		args   args
		want   want
	}{
		{
			name: "new keys are added as is",
			fields: fields{
				dstJSON: `{}`,
			},
			args: args{
				v: struct {
					Name string `json:"name"`
				}{Name: "Alice"},
			},
			want: want{
				dst: map[string]string{
					"name": `"Alice"`,
				},
			},
		},
		{
			name: "for a duplicate scalar key the existing value is kept (first wins)",
			fields: fields{
				dstJSON: `{"name":"existing"}`,
			},
			args: args{
				v: struct {
					Name string `json:"name"`
				}{Name: "new"},
			},
			want: want{
				dst: map[string]string{
					"name": `"existing"`,
				},
			},
		},
		{
			name: "duplicate object keys are merged recursively",
			fields: fields{
				dstJSON: `{"profile":{"id":"1"}}`,
			},
			args: args{
				v: struct {
					Profile struct {
						Name string `json:"name"`
					} `json:"profile"`
				}{
					Profile: struct {
						Name string `json:"name"`
					}{Name: "Alice"},
				},
			},
			want: want{
				dst: map[string]string{
					"profile": `{"id":"1","name":"Alice"}`,
				},
			},
		},
		{
			// By default json/v2 outputs map members in iteration order. Without a fixed order, the output
			// changes on every run even for the same input
			name: "members of the merged object are sorted by key in ascending order",
			fields: fields{
				dstJSON: `{"profile":{"e":"5","c":"3","a":"1"}}`,
			},
			args: args{
				v: struct {
					Profile struct {
						F string `json:"f"`
						D string `json:"d"`
						B string `json:"b"`
					} `json:"profile"`
				}{
					Profile: struct {
						F string `json:"f"`
						D string `json:"d"`
						B string `json:"b"`
					}{F: "6", D: "4", B: "2"},
				},
			},
			want: want{
				dst: map[string]string{
					"profile": `{"a":"1","b":"2","c":"3","d":"4","e":"5","f":"6"}`,
				},
			},
		},
		{
			name: "members of maps inside v are sorted by key in ascending order",
			fields: fields{
				dstJSON: `{}`,
			},
			args: args{
				v: struct {
					Labels map[string]string `json:"labels"`
				}{
					Labels: map[string]string{"e": "5", "c": "3", "a": "1", "f": "6", "d": "4", "b": "2"},
				},
			},
			want: want{
				dst: map[string]string{
					"labels": `{"a":"1","b":"2","c":"3","d":"4","e":"5","f":"6"}`,
				},
			},
		},
		{
			name: "duplicate arrays of the same length are merged element by element",
			fields: fields{
				dstJSON: `{"items":[{"id":"1"}]}`,
			},
			args: args{
				v: struct {
					Items []struct {
						Name string `json:"name"`
					} `json:"items"`
				}{
					Items: []struct {
						Name string `json:"name"`
					}{{Name: "A"}},
				},
			},
			want: want{
				dst: map[string]string{
					"items": `[{"id":"1","name":"A"}]`,
				},
			},
		},
		{
			name: "for arrays of different lengths the existing value is kept",
			fields: fields{
				dstJSON: `{"items":[{"id":"1"},{"id":"2"}]}`,
			},
			args: args{
				v: struct {
					Items []struct {
						Name string `json:"name"`
					} `json:"items"`
				}{
					Items: []struct {
						Name string `json:"name"`
					}{{Name: "A"}},
				},
			},
			want: want{
				dst: map[string]string{
					"items": `[{"id":"1"},{"id":"2"}]`,
				},
			},
		},
		{
			name: "a value that does not encode to an object is an error",
			fields: fields{
				dstJSON: `{}`,
			},
			args: args{
				v: "not an object",
			},
			want: want{
				err: cmpopts.AnyError,
			},
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			dst := mustUnmarshalJSONObject(t, tt.fields.dstJSON)
			err := MergeJSONObject(dst, tt.args.v)

			if diff := cmp.Diff(tt.want.err, err, cmpopts.EquateErrors()); diff != "" {
				t.Errorf("error diff(-want +got): %s", diff)
			}

			if tt.want.err != nil {
				return
			}

			if diff := cmp.Diff(tt.want.dst, jsonValuesToStrings(dst)); diff != "" {
				t.Errorf("diff(-want +got): %s", diff)
			}
		})
	}
}

func mustUnmarshalJSONObject(t *testing.T, jsonStr string) map[string]jsontext.Value {
	t.Helper()

	var dst map[string]jsontext.Value
	if err := json.Unmarshal([]byte(jsonStr), &dst); err != nil {
		t.Fatalf("setup dst: %v", err)
	}
	return dst
}

func jsonValuesToStrings(m map[string]jsontext.Value) map[string]string {
	out := make(map[string]string, len(m))
	for key, value := range m {
		out[key] = string(value)
	}
	return out
}

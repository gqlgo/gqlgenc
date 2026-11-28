package client

import (
	"encoding/json/jsontext"
	json "encoding/json/v2"
	"fmt"
)

// MergeJSONObject encodes v as a JSON object and merges its members into dst. The MarshalJSONTo of response
// types containing fragments uses it to flatten the fragment fields (which default marshaling does not output
// because they are json:"-") into the same object as the parent and output them again.
//
// Duplicate keys are resolved following GraphQL selection merging. The server merges selections of the same
// response key into one object, so the parent type and a fragment type may have different subfields under the
// same key. If both are objects they are merged recursively, if both are arrays of the same length they are merged
// element by element, and otherwise the existing value is kept.
//
// Zero-valued fields are omitted, so the output is not the server's response itself but "JSON that decodes back to
// the same Go value".
//
// The same input always produces the same JSON. Maps inside v and the results of recursively merging objects with
// duplicate keys have their members sorted by key in ascending order.
func MergeJSONObject(dst map[string]jsontext.Value, v any) error {
	// Omit zero-valued fields from the output. Fields absent from the response (such as unshared fields of
	// fragments on union / interface members) are zero values after decoding, and outputting them again would
	// fail validation (enums, etc.) when decoding back. Omitting them makes them return to zero values on decoding,
	// so the value round trip (marshal → unmarshal yields the original Go value) holds.
	//
	// By default, json/v2 outputs map members in iteration order (which changes on every run). To get the same JSON
	// from the same input every time, json.Deterministic sorts them by key in ascending order.
	data, err := json.Marshal(v, json.OmitZeroStructFields(true), json.Deterministic(true))
	if err != nil {
		return fmt.Errorf("marshal for merge: %w", err)
	}
	var members map[string]jsontext.Value
	if err := json.Unmarshal(data, &members); err != nil {
		return fmt.Errorf("merge source must be a JSON object: %w", err)
	}
	for key, value := range members {
		merged, err := mergeValue(dst[key], value)
		if err != nil {
			return fmt.Errorf("merge member %q: %w", key, err)
		}
		dst[key] = merged
	}
	return nil
}

func mergeValue(dst, src jsontext.Value) (jsontext.Value, error) {
	if dst == nil {
		return src, nil
	}
	if dst.Kind() == '{' && src.Kind() == '{' {
		var dstObj map[string]jsontext.Value
		if err := json.Unmarshal(dst, &dstObj); err != nil {
			return dst, fmt.Errorf("decode dst object: %w", err)
		}
		var srcObj map[string]jsontext.Value
		if err := json.Unmarshal(src, &srcObj); err != nil {
			return dst, fmt.Errorf("decode src object: %w", err)
		}
		for key, value := range srcObj {
			merged, err := mergeValue(dstObj[key], value)
			if err != nil {
				return dst, fmt.Errorf("merge object member %q: %w", key, err)
			}
			dstObj[key] = merged
		}
		// dstObj is a map, so output it sorted by key in ascending order (see the comment on MergeJSONObject for why).
		data, err := json.Marshal(dstObj, json.Deterministic(true))
		if err != nil {
			return dst, fmt.Errorf("encode merged object: %w", err)
		}
		return data, nil
	}
	if dst.Kind() == '[' && src.Kind() == '[' {
		var dstArr []jsontext.Value
		if err := json.Unmarshal(dst, &dstArr); err != nil {
			return dst, fmt.Errorf("decode dst array: %w", err)
		}
		var srcArr []jsontext.Value
		if err := json.Unmarshal(src, &srcArr); err != nil {
			return dst, fmt.Errorf("decode src array: %w", err)
		}
		if len(dstArr) != len(srcArr) {
			return dst, nil
		}
		for i := range dstArr {
			merged, err := mergeValue(dstArr[i], srcArr[i])
			if err != nil {
				return dst, fmt.Errorf("merge array element %d: %w", i, err)
			}
			dstArr[i] = merged
		}
		data, err := json.Marshal(dstArr)
		if err != nil {
			return dst, fmt.Errorf("encode merged array: %w", err)
		}
		return data, nil
	}
	return dst, nil
}

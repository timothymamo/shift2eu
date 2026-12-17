package shellgate

import (
	"bytes"
	"encoding/json"
	"strings"
)

// JSONString decodes raw, which must be a JSON string.
func JSONString(raw json.RawMessage) (string, bool) {
	var s string
	if len(raw) == 0 || raw[0] != '"' || json.Unmarshal(raw, &s) != nil {
		return "", false
	}

	return s, true
}

// ObjectKeys walks the object data, valid JSON that starts with '{', once,
// token by token, and returns the raw values of the named keys it holds. It
// returns false for an object that names a key twice, or names one of the
// keys in another case: encoding/json matches a key case-insensitively and
// keeps the last one, so such an object could read as another one (issue
// #590, auditor L2). The audit's judgement reads every object of the
// transcript with it (issue #599), and the gate the hook input and its
// tool_input. Called with no names, as for a tool_use's input, it refuses
// only a key named twice exactly and folds no case: every key is another one.
// The decoder's errors are never returned: they can quote the input.
func ObjectKeys(data []byte, names ...string) (map[string]json.RawMessage, bool) {
	dec := json.NewDecoder(bytes.NewReader(data))
	dec.UseNumber()

	if tok, err := dec.Token(); err != nil || tok != json.Delim('{') {
		return nil, false
	}

	values := map[string]json.RawMessage{}
	seen := map[string]bool{}

	for dec.More() {
		tok, err := dec.Token()
		if err != nil {
			return nil, false
		}

		key, isKey := tok.(string)
		if !isKey || seen[key] {
			return nil, false
		}

		seen[key] = true

		wanted, otherCase := keyOf(key, names)

		switch {
		case wanted:
			var raw json.RawMessage
			err = dec.Decode(&raw)
			values[key] = raw
		case otherCase:
			return nil, false
		default:
			err = skipValue(dec)
		}

		if err != nil {
			return nil, false
		}
	}

	if tok, err := dec.Token(); err != nil || tok != json.Delim('}') {
		return nil, false
	}

	return values, true
}

// keyOf reports whether key is one of names, or one of them in another case.
func keyOf(key string, names []string) (exact, otherCase bool) {
	for _, name := range names {
		if key == name {
			return true, false
		}

		if strings.EqualFold(key, name) {
			otherCase = true
		}
	}

	return false, otherCase
}

// skipValue reads one JSON value of dec, token by token, without keeping it.
func skipValue(dec *json.Decoder) error {
	depth := 0

	for {
		tok, err := dec.Token()
		if err != nil {
			return err
		}

		switch tok {
		case json.Delim('{'), json.Delim('['):
			depth++
		case json.Delim('}'), json.Delim(']'):
			depth--
		}

		if depth == 0 {
			return nil
		}
	}
}

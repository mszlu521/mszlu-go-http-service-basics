package main

import (
	"bytes"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"strconv"
	"unicode/utf8"
)

// readObject bounds raw bytes before parsing. It does not validate Content-Type.
func readObject(w http.ResponseWriter, r *http.Request, limit int64, fields []string, output any) error {
	data, err := io.ReadAll(http.MaxBytesReader(w, r.Body, limit))
	if err != nil {
		return errors.New("invalid or oversized JSON body")
	}
	if err := validateJSON(data); err != nil {
		return err
	}
	if _, err := exactFields(data, fields...); err != nil {
		return err
	}
	return json.Unmarshal(data, output)
}

// encoding/json replaces malformed Unicode; this contract rejects it instead.
func validateJSON(data []byte) error {
	if !utf8.Valid(data) || !json.Valid(data) {
		return errors.New("body must contain exactly one valid UTF-8 JSON value")
	}
	inside := false
	for index := 0; index < len(data); index++ {
		switch data[index] {
		case '"':
			inside = !inside
		case '\\':
			if !inside {
				continue
			}
			if data[index+1] != 'u' {
				index++ // Skip escaped quote or escaped backslash, too.
				continue
			}
			code, _ := strconv.ParseUint(string(data[index+2:index+6]), 16, 16)
			if code >= 0xD800 && code <= 0xDBFF {
				if index+12 > len(data) || string(data[index+6:index+8]) != `\u` {
					return errors.New("unpaired Unicode surrogate")
				}
				low, err := strconv.ParseUint(string(data[index+8:index+12]), 16, 16)
				if err != nil || low < 0xDC00 || low > 0xDFFF {
					return errors.New("unpaired Unicode surrogate")
				}
				index += 11
			} else if code >= 0xDC00 && code <= 0xDFFF {
				return errors.New("unpaired Unicode surrogate")
			} else {
				index += 5
			}
		}
	}
	decoder := json.NewDecoder(bytes.NewReader(data))
	return uniqueJSONValue(decoder)
}

// The total byte limit bounds work; json.Valid has already checked syntax/depth.
func uniqueJSONValue(decoder *json.Decoder) error {
	token, err := decoder.Token()
	if err != nil {
		return err
	}
	delimiter, container := token.(json.Delim)
	if !container {
		return nil
	}
	seen := make(map[string]bool)
	for decoder.More() {
		if delimiter == '{' {
			key, err := decoder.Token()
			if err != nil {
				return err
			}
			name := key.(string)
			if seen[name] {
				return errors.New("duplicate JSON field")
			}
			seen[name] = true
		}
		if err := uniqueJSONValue(decoder); err != nil {
			return err
		}
	}
	_, err = decoder.Token()
	return err
}

func exactFields(data []byte, fields ...string) (map[string]json.RawMessage, error) {
	var object map[string]json.RawMessage
	if err := json.Unmarshal(data, &object); err != nil || object == nil || len(object) != len(fields) {
		return nil, errors.New("missing or unknown JSON field")
	}
	for _, name := range fields {
		if _, exists := object[name]; !exists {
			return nil, errors.New("missing or unknown JSON field")
		}
	}
	return object, nil
}

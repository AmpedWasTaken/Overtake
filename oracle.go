package main

import (
	"bytes"
	"encoding/json"
	"errors"
	"io"
)

// parseSuccess rejects ambiguous or duplicated fields instead of silently
// accepting the last occurrence, as ordinary map decoding would.
func parseSuccess(body []byte, field string) (bool, error) {
	d := json.NewDecoder(bytes.NewReader(body))
	t, err := d.Token()
	if err != nil || t != json.Delim('{') {
		return false, errors.New("expected JSON object")
	}
	found := false
	accepted := false
	for d.More() {
		key, err := d.Token()
		if err != nil {
			return false, errors.New("invalid JSON object")
		}
		var value json.RawMessage
		if err := d.Decode(&value); err != nil {
			return false, errors.New("invalid JSON value")
		}
		if key != field {
			continue
		}
		if found {
			return false, errors.New("duplicate success field")
		}
		found = true
		switch string(bytes.TrimSpace(value)) {
		case "true":
			accepted = true
		case "false":
		default:
			return false, errors.New("success field is not boolean")
		}
	}
	t, err = d.Token()
	if err != nil || t != json.Delim('}') {
		return false, errors.New("invalid JSON object")
	}
	if _, err := d.Token(); err != io.EOF {
		return false, errors.New("unexpected trailing JSON data")
	}
	if !found {
		return false, errors.New("success field missing")
	}
	return accepted, nil
}

// Package jsoncheck rejects ambiguous JSON before domain-specific decoding.
package jsoncheck

import (
	"bytes"
	"encoding/json"
	"errors"
	"io"
)

// Unique rejects duplicate keys (including escaped aliases), trailing values
// and excessive nesting. Returned errors never include input text or keys.
func Unique(raw []byte, maxDepth int) error {
	d := json.NewDecoder(bytes.NewReader(raw))
	var value func(int) error
	value = func(depth int) error {
		if depth > maxDepth {
			return errors.New("nesting limit")
		}
		token, err := d.Token()
		if err != nil {
			return errors.New("invalid JSON")
		}
		delim, ok := token.(json.Delim)
		if !ok {
			return nil
		}
		seen := map[string]bool{}
		for d.More() {
			if delim == '{' {
				key, err := d.Token()
				if err != nil {
					return errors.New("invalid JSON")
				}
				name, ok := key.(string)
				if !ok || seen[name] {
					return errors.New("duplicate key")
				}
				seen[name] = true
			}
			if err := value(depth + 1); err != nil {
				return err
			}
		}
		if _, err := d.Token(); err != nil {
			return errors.New("invalid JSON")
		}
		return nil
	}
	if err := value(0); err != nil {
		return err
	}
	if _, err := d.Token(); err != io.EOF {
		return errors.New("trailing content")
	}
	return nil
}

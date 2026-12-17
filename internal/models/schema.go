package models

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"sync"
	"unicode/utf8"

	projectspec "github.com/goplus/builder/project-spec"
	"github.com/santhosh-tekuri/jsonschema/v6"
)

// Register the pinned schema bundle before resolving cross-format references.
var schemas = sync.OnceValues(func() (map[string]*jsonschema.Schema, error) {
	c := jsonschema.NewCompiler()
	c.UseLoader(jsonschema.SchemeURLLoader{})
	paths, err := fs.Glob(projectspec.Schemas, "*/*.schema.json")
	if err != nil {
		return nil, err
	}
	ids := map[string]string{}
	for _, name := range paths {
		data, err := projectspec.Schemas.ReadFile(name)
		if err != nil {
			return nil, err
		}
		var doc object
		if err = json.Unmarshal(data, &doc); err != nil {
			return nil, err
		}
		id, ok := doc["$id"].(string)
		if !ok {
			return nil, fmt.Errorf("%s: missing schema ID", name)
		}
		if err = c.AddResource(id, doc); err != nil {
			return nil, err
		}
		ids[name] = id
	}
	result := map[string]*jsonschema.Schema{}
	for name, id := range ids {
		compiled, err := c.Compile(id)
		if err != nil {
			return nil, err
		}
		result[name] = compiled
	}
	return result, nil
})

func validate(key string, value any) error {
	all, err := schemas()
	if err != nil {
		return err
	}
	s := all[key+".schema.json"]
	if s == nil {
		return fmt.Errorf("unknown schema %s", key)
	}
	return s.Validate(value)
}

// Decode tokens so duplicate keys are rejected before a map can hide them.
func decode(data []byte) (any, error) {
	if !utf8.Valid(data) {
		return nil, errors.New("invalid UTF-8")
	}
	d := json.NewDecoder(bytes.NewReader(data))
	d.UseNumber()
	v, err := readValue(d)
	if err != nil {
		return nil, err
	}
	if _, err = d.Token(); err != io.EOF {
		return nil, errors.New("trailing JSON data")
	}
	return v, nil
}
func readValue(d *json.Decoder) (any, error) {
	t, err := d.Token()
	if err != nil {
		return nil, err
	}
	var result any
	switch t {
	case json.Delim('{'):
		o := object{}
		for d.More() {
			key, err := d.Token()
			if err != nil {
				return nil, err
			}
			k := key.(string)
			if _, exists := o[k]; exists {
				return nil, fmt.Errorf("duplicate key %q at byte %d", k, d.InputOffset())
			}
			o[k], err = readValue(d)
			if err != nil {
				return nil, err
			}
		}
		result = o
	case json.Delim('['):
		a := []any{}
		for d.More() {
			v, err := readValue(d)
			if err != nil {
				return nil, err
			}
			a = append(a, v)
		}
		result = a
	default:
		return t, nil
	}
	_, err = d.Token()
	return result, err
}

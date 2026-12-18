package models

import (
	"cmp"
	"errors"
	"fmt"
	"slices"
	"strings"

	"github.com/santhosh-tekuri/jsonschema/v6"
)

// Diagnostic locates a problem relative to the outer project root.
// Pointer is a JSON Pointer within Path, or empty for a file-level problem.
type Diagnostic struct {
	Path    string `json:"path"`
	Pointer string `json:"pointer,omitempty"`
	Message string `json:"message"`
}

func (d Diagnostic) Error() string {
	location := d.Path
	if d.Pointer != "" {
		location += "#" + d.Pointer
	}
	return location + ": " + d.Message
}

func problem(file, pointer, format string, args ...any) Diagnostic {
	return Diagnostic{file, pointer, fmt.Sprintf(format, args...)}
}

func schemaProblems(file string, err error) error {
	var validation *jsonschema.ValidationError
	if !errors.As(err, &validation) {
		return problem(file, "", "%v", err)
	}
	var problems []error
	var visit func(jsonschema.OutputUnit)
	visit = func(unit jsonschema.OutputUnit) {
		if len(unit.Errors) == 0 && unit.Error != nil {
			problems = append(problems, Diagnostic{file, unit.InstanceLocation, unit.Error.String()})
		}
		for _, child := range unit.Errors {
			visit(child)
		}
	}
	visit(*validation.DetailedOutput())
	if len(problems) == 0 {
		return problem(file, "", "%v", err)
	}
	return errors.Join(problems...)
}

// CheckDir reports format errors without exposing a partially loaded model.
func CheckDir(dir string) ([]Diagnostic, error) {
	_, err := OpenDir(dir)
	return diagnostics(err)
}

// Check validates a file set without taking ownership of it.
func Check(files Files) ([]Diagnostic, error) {
	_, err := loadSnapshot(files)
	return diagnostics(err)
}

// An ordinary I/O failure is returned to the caller unchanged.
func diagnostics(err error) ([]Diagnostic, error) {
	out := []Diagnostic{}
	var visit func(error) error
	visit = func(err error) error {
		switch e := err.(type) {
		case nil:
		case Diagnostic:
			out = append(out, e)
		case interface{ Unwrap() []error }:
			for _, child := range e.Unwrap() {
				if err := visit(child); err != nil {
					return err
				}
			}
		default:
			return err
		}
		return nil
	}
	if err := visit(err); err != nil {
		return nil, err
	}
	slices.SortFunc(out, func(a, b Diagnostic) int {
		return cmp.Or(cmp.Compare(a.Path, b.Path), cmp.Compare(a.Pointer, b.Pointer), cmp.Compare(a.Message, b.Message))
	})
	return out, nil
}

func pointerToken(s string) string {
	return strings.ReplaceAll(strings.ReplaceAll(s, "~", "~0"), "/", "~1")
}

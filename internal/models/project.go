// Package models reads, edits and writes portable XBuilder projects.
// A Project and its embedded projects share one in-memory file tree.
package models

import (
	"bytes"
	"encoding/json"
	"fmt"
	"io"
	"io/fs"
	"maps"
	"path"
	"slices"
	"strings"
	"unicode/utf8"
)

type Type string

const (
	GameType       Type = "game"
	GuidedType     Type = "guided-lesson"
	PlaygroundType Type = "playground-lesson"
	metadataFile        = "builder-meta.json"
	aiFile              = "builder-ai-description.md"
	hashFile            = "builder-ai-description.hash"
)

// Files maps project-relative POSIX paths to their contents.
type Files map[string][]byte
type object = map[string]any

// Project provides the metadata and serialization shared by GameProject,
// GuidedLessonProject and PlaygroundLessonProject.
type Project interface {
	Type() Type
	// Root is the path prefix within the outer project, empty at the top level.
	Root() string
	Metadata() Metadata
	RawMetadata() map[string]any
	SetDisplayName(name string) error
	SetDescription(description string) error
	SetInstructions(instructions string) error
	SetExtraSettings(settings map[string]any) error
	Files() (Files, error)
	WriteXBP(w io.Writer) error
}

type projectBase struct {
	tree      *tree
	root      string
	thumbnail string
	meta      object
}

func (p *projectBase) Type() Type   { return Type(p.meta["type"].(string)) }
func (p *projectBase) Root() string { return p.root }

// RawMetadata returns a detached copy including type-specific and unknown fields.
func (p *projectBase) RawMetadata() map[string]any { return clone(p.meta).(object) }
func clone(v any) any {
	switch a := v.(type) {
	case object:
		out := maps.Clone(a)
		for k, val := range a {
			out[k] = clone(val)
		}
		return out
	case []any:
		out := slices.Clone(a)
		for i, val := range a {
			out[i] = clone(val)
		}
		return out
	}
	return v
}
func setString(cfg object, key, value string) error {
	if !utf8.ValidString(value) {
		return fmt.Errorf("%s: invalid UTF-8", key)
	}
	cfg[key] = value
	return nil
}

func (p *projectBase) SetDisplayName(name string) error {
	return setString(p.meta, "displayName", name)
}
func (p *projectBase) SetDescription(description string) error {
	return setString(p.meta, "description", description)
}
func (p *projectBase) SetInstructions(instructions string) error {
	return setString(p.meta, "instructions", instructions)
}

// encoding/json replaces invalid UTF-8 in JSON strings during marshaling.
func validJSONText(value any) bool {
	switch v := value.(type) {
	case string:
		return utf8.ValidString(v)
	case object:
		for key, child := range v {
			if !utf8.ValidString(key) || !validJSONText(child) {
				return false
			}
		}
	case []any:
		for _, child := range v {
			if !validJSONText(child) {
				return false
			}
		}
	}
	return true
}

func (p *projectBase) SetExtraSettings(settings map[string]any) error {
	// Round trip to detach caller data and normalize JSON types.
	b, err := json.Marshal(settings)
	if err != nil {
		return err
	}
	if !validJSONText(settings) {
		return fmt.Errorf("extra settings contain invalid UTF-8")
	}
	v, err := decode(b)
	if err != nil {
		return err
	}
	next := maps.Clone(p.meta)
	if settings == nil {
		delete(next, "extraSettings")
	} else {
		next["extraSettings"] = v
	}
	if err = validate("storage/builder-meta", next); err != nil {
		return err
	}
	p.meta = next
	p.tree.docs[p.file(metadataFile)].value = next
	return nil
}

type document struct {
	value   object
	initial []byte
}

// source exists only while loading. Local files are read on demand.
type source struct {
	paths []string
	read  func(string) ([]byte, error)
}

type tree struct {
	source *source
	files  Files
	docs   map[string]*document
}

func (p *projectBase) file(rel string) string { return p.root + rel }
func (p *projectBase) text(rel string) string { return string(p.tree.files[p.file(rel)]) }
func (p *projectBase) setText(rel, s string) error {
	if !utf8.ValidString(s) {
		return problem(p.file(rel), "", "invalid UTF-8")
	}
	if p.text(rel) != s {
		p.tree.files[p.file(rel)] = []byte(s)
	}
	return nil
}
func (p *projectBase) require(rel string) error {
	name := p.file(rel)
	if _, ok := p.tree.files[name]; ok {
		return nil
	}
	if p.tree.source.read == nil {
		return problem(name, "", "missing file")
	}
	data, err := p.tree.source.read(name)
	if err != nil {
		if err == fs.ErrNotExist {
			return problem(name, "", "missing file")
		}
		return err
	}
	p.tree.files[name] = data
	return nil
}

func (p *projectBase) optionalText(rel string) error {
	if _, ok := slices.BinarySearch(p.tree.source.paths, p.file(rel)); ok {
		return p.requireText(rel)
	}
	return nil
}

func (p *projectBase) doc(rel, schema string) (object, error) {
	name := p.file(rel)
	if err := p.require(rel); err != nil {
		return nil, err
	}
	value, err := decode(p.tree.files[name])
	if err == nil {
		err = validate(schema, value)
	}
	if err != nil {
		return nil, schemaProblems(name, err)
	}
	ob := value.(object)
	if err := checkNumbers(name, schema, ob); err != nil {
		return nil, err
	}
	initial, err := json.Marshal(ob)
	if err != nil {
		return nil, err
	}
	p.tree.docs[name] = &document{ob, initial}
	return ob, nil
}

func valid(name string) bool {
	return fs.ValidPath(name) && name != "." && !strings.ContainsRune(name, 0)
}
func names(files Files) []string { return slices.Sorted(maps.Keys(files)) }

// Load takes a snapshot. Unknown files and fields survive edits.
func Load(files Files) (Project, error) {
	snapshot := make(Files, len(files))
	for name, data := range files {
		snapshot[name] = bytes.Clone(data)
	}
	return loadSnapshot(snapshot)
}

func loadSnapshot(files Files) (Project, error) {
	paths := names(files)
	for _, name := range paths {
		if !valid(name) {
			return nil, problem(name, "", "invalid project path %q", name)
		}
		for dir := path.Dir(name); dir != "."; dir = path.Dir(dir) {
			if _, ok := files[dir]; ok {
				return nil, problem(name, "", "parent %s is a file", dir)
			}
		}
	}
	return loadSource(&source{paths: paths}, files)
}

func loadSource(src *source, files Files) (Project, error) {
	t := &tree{source: src, files: files, docs: map[string]*document{}}
	defer func() { t.source = nil }()
	p, err := loadBase(t, "")
	if err != nil {
		return nil, err
	}
	var project Project
	switch p.Type() {
	case GameType:
		project, err = loadGame(p)
	case GuidedType:
		project, err = loadGuided(p)
	case PlaygroundType:
		project, err = loadPlayground(p)
	default:
		return nil, fmt.Errorf("unsupported project type %q", p.Type())
	}
	if err != nil {
		return nil, err
	}
	return project, nil
}

func loadBase(t *tree, root string) (*projectBase, error) {
	p := &projectBase{tree: t, root: root}
	var err error
	p.meta, err = p.doc(metadataFile, "storage/builder-meta")
	if err != nil {
		return nil, err
	}
	for _, name := range t.source.paths {
		if !strings.HasPrefix(name, root) {
			continue
		}
		rel := strings.TrimPrefix(name, root)
		if strings.HasPrefix(rel, "builder-thumbnail.") && !strings.Contains(rel, "/") {
			if p.thumbnail != "" || rel == "builder-thumbnail." {
				return nil, problem(name, "", "invalid or duplicate thumbnail")
			}
			p.thumbnail = name
			if err := p.require(rel); err != nil {
				return nil, err
			}
		}
		if rel == aiFile || rel == hashFile {
			if err := p.requireText(rel); err != nil {
				return nil, err
			}
		}
	}
	return p, nil
}

// Files validates a snapshot of this project only, rebasing embedded paths.
// Unchanged JSON retains its original whitespace, key order and numeric spelling.
func (p *projectBase) Files() (Files, error) {
	out := Files{}
	for name, b := range p.tree.files {
		rel, ok := strings.CutPrefix(name, p.root)
		if !ok {
			continue
		}
		if d := p.tree.docs[name]; d != nil {
			encoded, err := json.Marshal(d.value)
			if err != nil {
				return nil, fmt.Errorf("%s: %w", rel, err)
			}
			if !bytes.Equal(encoded, d.initial) {
				b = append(encoded, '\n')
			}
		}
		out[rel] = bytes.Clone(b)
	}
	if _, err := loadSnapshot(out); err != nil {
		return nil, err
	}
	return out, nil
}

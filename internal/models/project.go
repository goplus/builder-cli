// Package models reads, edits and writes portable XBuilder projects.
// A Project and its embedded projects share one in-memory file tree.
package models

import (
	"bytes"
	"encoding/json"
	"fmt"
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
)

// Files maps project-relative POSIX paths to their contents.
type Files map[string][]byte
type object = map[string]any

// Project owns metadata and exactly one of *Game, *GuidedLesson or *PlaygroundLesson.
type Project struct {
	tree    *tree
	root    string
	meta    object
	content Content
}
type Content interface{ projectContent() }

func (p *Project) Content() Content { return p.content }
func (p *Project) Type() Type       { return Type(p.meta["type"].(string)) }
func (p *Project) Root() string     { return p.root }

// Metadata returns a detached copy including type-specific and unknown fields.
func (p *Project) Metadata() map[string]any { return clone(p.meta).(object) }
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
func (p *Project) SetDisplayName(name string)          { p.meta["displayName"] = name }
func (p *Project) SetDescription(description string)   { p.meta["description"] = description }
func (p *Project) SetInstructions(instructions string) { p.meta["instructions"] = instructions }
func (p *Project) SetExtraSettings(settings map[string]any) error {
	// Round trip to detach caller data and normalize JSON types.
	b, err := json.Marshal(settings)
	if err != nil {
		return err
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
type tree struct {
	files Files
	docs  map[string]*document
}

func (p *Project) file(rel string) string { return p.root + rel }
func (p *Project) text(rel string) string { return string(p.tree.files[p.file(rel)]) }
func (p *Project) setText(rel, s string)  { p.tree.files[p.file(rel)] = []byte(s) }
func (p *Project) require(rel string) error {
	if _, ok := p.tree.files[p.file(rel)]; !ok {
		return fmt.Errorf("%s: %w", p.file(rel), fs.ErrNotExist)
	}
	return nil
}
func (p *Project) doc(rel, schema string) (object, error) {
	name := p.file(rel)
	if err := p.require(rel); err != nil {
		return nil, err
	}
	value, err := decode(p.tree.files[name])
	if err == nil {
		err = validate(schema, value)
	}
	if err != nil {
		return nil, fmt.Errorf("%s: %w", name, err)
	}
	ob := value.(object)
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
func Load(files Files) (*Project, error) {
	t := &tree{Files{}, map[string]*document{}}
	for _, name := range names(files) {
		if !valid(name) {
			return nil, fmt.Errorf("invalid project path %q", name)
		}
		for dir := path.Dir(name); dir != "."; dir = path.Dir(dir) {
			if _, ok := files[dir]; ok {
				return nil, fmt.Errorf("%s: parent %s is a file", name, dir)
			}
		}
		t.files[name] = bytes.Clone(files[name])
	}
	return open(t, "", false)
}

func open(t *tree, root string, embedded bool) (*Project, error) {
	p := &Project{tree: t, root: root}
	var err error
	p.meta, err = p.doc(metadataFile, "storage/builder-meta")
	if err != nil {
		return nil, err
	}
	if embedded && p.Type() != GameType {
		return nil, fmt.Errorf("%s%s: expected game", root, metadataFile)
	}
	var thumb bool
	for _, name := range names(t.files) {
		if !strings.HasPrefix(name, root) {
			continue
		}
		rel := strings.TrimPrefix(name, root)
		if strings.HasPrefix(rel, "builder-thumbnail.") && !strings.Contains(rel, "/") {
			if thumb || rel == "builder-thumbnail." {
				return nil, fmt.Errorf("%s: invalid or duplicate thumbnail", name)
			}
			thumb = true
		}
		if (rel == "builder-ai-description.md" || rel == "builder-ai-description.hash") && !utf8.Valid(t.files[name]) {
			return nil, fmt.Errorf("%s: invalid UTF-8", name)
		}
	}
	switch p.Type() {
	case GameType:
		p.content, err = loadGame(p)
	case GuidedType:
		p.content, err = loadGuided(p)
	case PlaygroundType:
		p.content, err = loadPlayground(p)
	default:
		return nil, fmt.Errorf("unsupported project type %q", p.Type())
	}
	if err != nil {
		return nil, err
	}
	return p, nil
}

// Files validates a snapshot of this project only, rebasing embedded paths.
// Unchanged JSON retains its original whitespace, key order and numeric spelling.
func (p *Project) Files() (Files, error) {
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
	if _, err := Load(out); err != nil {
		return nil, err
	}
	return out, nil
}

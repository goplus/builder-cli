package models

import (
	"encoding/json"
	"errors"
	"fmt"
	"go/token"
	"maps"
	"math"
	"path"
	"slices"
	"strings"
)

const stageFile = "assets/index.json"
const stageScript = "main.spx"

func spriteScript(name string) string { return name + ".spx" }

func resourceDir(kind, name string) string { return "assets/" + kind + "/" + name + "/" }

func str(o object, key string) string { s, _ := o[key].(string); return s }
func arr(o object, key string) []any  { a, _ := o[key].([]any); return a }
func obj(o object, key string) object { a, _ := o[key].(object); return a }

func (p *projectBase) asset(dir, rel string) error {
	if !valid(rel) || rel == indexFile {
		return problem(p.file(dir+indexFile), "", "invalid asset path %q", rel)
	}
	return p.require(dir + rel)
}

func (p *projectBase) resources(kind, schema string) (resources, error) {
	out := resources{}
	var errs []error
	ids := map[string]string{}
	prefix := p.file("assets/" + kind + "/")
	for _, file := range p.tree.source.paths {
		rest, ok := strings.CutPrefix(file, prefix)
		if !ok {
			continue
		}
		name, child, _ := strings.Cut(rest, "/")
		if child != indexFile {
			continue
		}
		dir := resourceDir(kind, name)
		cfg, err := p.doc(dir+indexFile, schema)
		if err != nil {
			errs = append(errs, err)
			continue
		}
		if id, has := cfg["builder_id"].(string); has {
			if other, dup := ids[id]; dup {
				errs = append(errs, problem(file, "/builder_id", "duplicate builder_id %q also used by %s", id, other))
			}
			ids[id] = name
		}
		rel := str(cfg, "path")
		switch kind {
		case "sprites":
			if !validSprite(name) {
				errs = append(errs, problem(file, "", "invalid sprite name %q", name))
			}
		case "fonts":
			if name == "default" {
				errs = append(errs, problem(file, "", "reserved font name"))
			}
			rel = str(arr(cfg, "faces")[0].(object), "path")
		}
		r := &resource{name: name, config: cfg}
		if kind != "sprites" {
			if err := p.asset(dir, rel); err != nil {
				errs = append(errs, err)
				continue
			}
			r.path = dir + rel
		}
		out[name] = r
	}
	return out, errors.Join(errs...)
}
func validSprite(name string) bool {
	return token.IsIdentifier(name) && !slices.Contains(strings.Fields("main println error nil true false iota int float64 string bool void"), name)
}

// GameProject uses the same relative paths in standalone and embedded projects.
type GameProject struct {
	*projectBase
	stage                  object
	sprites, sounds, fonts resources
}

func loadGame(p *projectBase) (*GameProject, error) {
	if p.Type() != GameType {
		return nil, problem(p.file(metadataFile), "/type", "expected game")
	}
	stage, stageErr := p.doc(stageFile, "game/index")
	sprites, spriteErr := p.resources("sprites", "game/sprite")
	sounds, soundErr := p.resources("sounds", "game/sound")
	fonts, fontErr := p.resources("fonts", "game/font")
	if err := errors.Join(stageErr, spriteErr, soundErr, fontErr); err != nil {
		return nil, err
	}
	g := &GameProject{projectBase: p, stage: stage, sprites: sprites, sounds: sounds, fonts: fonts}
	if err := p.optionalText(stageScript); err != nil {
		return nil, err
	}
	for _, name := range slices.Sorted(maps.Keys(g.sprites)) {
		if err := p.optionalText(spriteScript(name)); err != nil {
			return nil, err
		}
	}
	return g, g.checkReferences()
}

// RawStage returns a detached copy of the stage JSON including extensions.
func (g *GameProject) RawStage() map[string]any { return clone(g.stage).(object) }
func (g *GameProject) Script() string           { return g.text(stageScript) }
func (g *GameProject) SetScript(s string) error { return g.setText(stageScript, s) }
func (g *GameProject) Sprite(name string) (*Sprite, error) {
	r, ok := g.sprites[name]
	if !ok {
		return nil, fmt.Errorf("sprite %q not found", name)
	}
	return &Sprite{g, r}, nil
}

// Sprite is a live handle to one sprite in a GameProject.
type Sprite struct {
	g *GameProject
	*resource
}

func (s *Sprite) Script() string              { return s.g.text(spriteScript(s.name)) }
func (s *Sprite) SetScript(code string) error { return s.g.setText(spriteScript(s.name), code) }

// checkNumbers validates the range of typed fields when loading.
func num(v any) float64 {
	switch n := v.(type) {
	case json.Number:
		f, _ := n.Float64()
		return f
	case float64:
		return n
	default:
		return 0
	}
}
func (s *Sprite) Position() (x, y float64) { return num(s.config["x"]), num(s.config["y"]) }

// MoveTo sets world coordinates, leaving absent zero-valued axes untouched.
func (s *Sprite) MoveTo(x, y float64) error {
	if !finite(x) || !finite(y) {
		return fmt.Errorf("non-finite position for %s", s.name)
	}
	ox, oy := s.Position()
	if x != ox {
		s.config["x"] = x
	}
	if y != oy {
		s.config["y"] = y
	}
	return nil
}
func finite(n float64) bool { return !math.IsInf(n, 0) && !math.IsNaN(n) }

// SetCollision replaces the collider with dimensions or polygon vertices in SPX order.
func (s *Sprite) SetCollision(shape string, params ...float64) error {
	arity, ok := map[string]int{"none": 0, "auto": 0, "circle": 1, "rect": 2, "capsule": 2, "polygon": -1}[shape]
	if !ok || arity >= 0 && len(params) != arity || arity < 0 && (len(params) < 6 || len(params)%2 != 0) {
		return fmt.Errorf("invalid %s collider with %d parameters", shape, len(params))
	}
	values := make([]any, len(params))
	for i, n := range params {
		if !finite(n) || arity > 0 && n <= 0 {
			return fmt.Errorf("invalid %s parameter %d", shape, i)
		}
		values[i] = n
	}
	if old, values := s.Collision(); old == shape && slices.Equal(values, params) {
		return nil
	}
	s.config["collisionShapeType"] = shape
	s.config["collisionShapeParams"] = values
	return nil
}

// RenameSound updates structured references. Scripts are never rewritten.
// Only the sound configuration and its referenced file move.
func (g *GameProject) RenameSound(old, name string) error {
	sound, err := g.Sound(old)
	if err != nil {
		return err
	}
	return sound.Rename(name)
}

// Rename moves the sound and updates animation actions. Script text is unchanged.
func (s *Sound) Rename(name string) error {
	g, r := s.game, s.resource
	old := r.name
	if old == name {
		return nil
	}
	if !valid(name) || strings.Contains(name, "/") {
		return fmt.Errorf("invalid sound name %q", name)
	}
	src, dst := g.file(resourceDir("sounds", old)), g.file(resourceDir("sounds", name))
	t := g.tree
	for file := range t.files {
		if file == path.Clean(dst) || strings.HasPrefix(file, dst) {
			return fmt.Errorf("%s already exists", dst)
		}
	}
	for _, rel := range []string{indexFile, str(r.config, "path")} {
		t.files[dst+rel] = t.files[src+rel]
		delete(t.files, src+rel)
	}
	t.docs[dst+indexFile] = t.docs[src+indexFile]
	delete(t.docs, src+indexFile)
	r.name = name
	r.path = resourceDir("sounds", name) + str(r.config, "path")
	g.sounds[name] = r
	delete(g.sounds, old)
	for _, sprite := range g.sprites {
		for _, animation := range obj(sprite.config, "fAnimations") {
			for _, key := range []string{"onPlay", "onStart"} {
				action := obj(animation.(object), key)
				if str(action, "play") == old {
					action["play"] = name
				}
			}
		}
	}
	return nil
}

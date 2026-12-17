package models

import (
	"fmt"
	"go/token"
	"maps"
	"math"
	"path"
	"slices"
	"strconv"
	"strings"
)

const stageFile = "assets/index.json"

func resourceDir(kind, name string) string { return "assets/" + kind + "/" + name + "/" }

// Resource is a detached view. Config includes extensions and paths relative to the resource.
type Resource struct {
	Name   string
	Config map[string]any
}

func list(records map[string]object) []Resource {
	out := make([]Resource, 0, len(records))
	for _, name := range slices.Sorted(maps.Keys(records)) {
		out = append(out, Resource{name, clone(records[name]).(object)})
	}
	return out
}
func str(o object, key string) string { s, _ := o[key].(string); return s }
func arr(o object, key string) []any  { a, _ := o[key].([]any); return a }
func obj(o object, key string) object { a, _ := o[key].(object); return a }

func (p *Project) asset(dir, rel string) error {
	if !valid(rel) || rel == indexFile {
		return fmt.Errorf("%s: invalid asset path %q", p.file(dir), rel)
	}
	return p.require(dir + rel)
}

func (p *Project) resources(kind, schema string) (map[string]object, error) {
	out := map[string]object{}
	ids := map[string]string{}
	prefix := p.file("assets/" + kind + "/")
	for _, file := range names(p.tree.files) {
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
			return nil, err
		}
		if id, has := cfg["builder_id"].(string); has {
			if other, dup := ids[id]; dup {
				return nil, fmt.Errorf("%s: duplicate builder_id %q also used by %s", file, id, other)
			}
			ids[id] = name
		}
		switch kind {
		case "sprites":
			if !validSprite(name) {
				return nil, fmt.Errorf("%s: invalid sprite name %q", file, name)
			}
		case "fonts":
			if name == "default" {
				return nil, fmt.Errorf("%s: reserved font name", file)
			}
			err = p.asset(dir, str(arr(cfg, "faces")[0].(object), "path"))
		default:
			err = p.asset(dir, str(cfg, "path"))
		}
		if err != nil {
			return nil, err
		}
		out[name] = cfg
	}
	return out, nil
}
func validSprite(name string) bool {
	return token.IsIdentifier(name) && !slices.Contains(strings.Fields("main println error nil true false iota int float64 string bool void"), name)
}

// Game uses the same relative paths in standalone and embedded projects.
type Game struct {
	p                      *Project
	stage                  object
	sprites, sounds, fonts map[string]object
}

func (*Game) projectContent() {}
func loadGame(p *Project) (*Game, error) {
	g := &Game{p: p}
	var err error
	g.stage, err = p.doc(stageFile, "game/index")
	if err != nil {
		return nil, err
	}
	g.sprites, err = p.resources("sprites", "game/sprite")
	if err != nil {
		return nil, err
	}
	g.sounds, err = p.resources("sounds", "game/sound")
	if err != nil {
		return nil, err
	}
	g.fonts, err = p.resources("fonts", "game/font")
	if err != nil {
		return nil, err
	}
	for file := range p.tree.files {
		rel, ok := strings.CutPrefix(file, p.root)
		if ok && !strings.Contains(rel, "/") && strings.HasSuffix(rel, ".spx") {
			if err := p.requireText(rel); err != nil {
				return nil, err
			}
		}
	}
	return g, g.checkReferences()
}

func (g *Game) Stage() map[string]any { return clone(g.stage).(object) }
func (g *Game) Sprites() []Resource   { return list(g.sprites) }
func (g *Game) Sounds() []Resource    { return list(g.sounds) }
func (g *Game) Fonts() []Resource     { return list(g.fonts) }
func (g *Game) Script() string        { return g.p.text("main.spx") }
func (g *Game) SetScript(s string)    { g.p.setText("main.spx", s) }
func (g *Game) Sprite(name string) (*Sprite, error) {
	cfg, ok := g.sprites[name]
	if !ok {
		return nil, fmt.Errorf("sprite %q not found", name)
	}
	return &Sprite{g, name, cfg}, nil
}

// Sprite is a live handle to one sprite in a Game.
type Sprite struct {
	g      *Game
	name   string
	config object
}

func (s *Sprite) Script() string           { return s.g.p.text(s.name + ".spx") }
func (s *Sprite) SetScript(code string)    { s.g.p.setText(s.name+".spx", code) }
func (s *Sprite) Config() map[string]any   { return clone(s.config).(object) }
func num(v any) float64                    { n, _ := strconv.ParseFloat(fmt.Sprint(v), 64); return n }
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
	s.config["collisionShapeType"] = shape
	s.config["collisionShapeParams"] = values
	return nil
}

// RenameSound updates structured references. Scripts are never rewritten.
// Only the sound configuration and its referenced file move.
func (g *Game) RenameSound(old, name string) error {
	cfg, ok := g.sounds[old]
	if !ok {
		return fmt.Errorf("unknown sound %q", old)
	}
	if old == name {
		return nil
	}
	if !valid(name) || strings.Contains(name, "/") {
		return fmt.Errorf("invalid sound name %q", name)
	}
	src, dst := g.p.file(resourceDir("sounds", old)), g.p.file(resourceDir("sounds", name))
	t := g.p.tree
	for file := range t.files {
		if file == path.Clean(dst) || strings.HasPrefix(file, dst) {
			return fmt.Errorf("%s already exists", dst)
		}
	}
	for _, rel := range []string{indexFile, str(cfg, "path")} {
		t.files[dst+rel] = t.files[src+rel]
		delete(t.files, src+rel)
	}
	t.docs[dst+indexFile] = t.docs[src+indexFile]
	delete(t.docs, src+indexFile)
	g.sounds[name] = cfg
	delete(g.sounds, old)
	for _, cfg := range g.sprites {
		for _, animation := range obj(cfg, "fAnimations") {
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

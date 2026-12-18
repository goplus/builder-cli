package models

import (
	"bytes"
	"cmp"
	"maps"
	"slices"
)

// Metadata is a detached view. Use RawMetadata to distinguish missing JSON
// fields from empty strings or to inspect extensions.
type Metadata struct {
	Type                                   Type
	DisplayName, Description, Instructions string
	ExtraSettings                          map[string]any
	Thumbnail                              []byte
	AIDescription, AIDescriptionHash       string
}

func (p *projectBase) Metadata() Metadata {
	return Metadata{
		Type:              p.Type(),
		DisplayName:       str(p.meta, "displayName"),
		Description:       str(p.meta, "description"),
		Instructions:      str(p.meta, "instructions"),
		ExtraSettings:     clone(obj(p.meta, "extraSettings")).(object),
		Thumbnail:         bytes.Clone(p.tree.files[p.thumbnail]),
		AIDescription:     p.text(aiFile),
		AIDescriptionHash: p.text(hashFile),
	}
}

// Size is measured in logical units. A nil size means the dimensions are implicit.
type Size struct{ Width, Height float64 }

func size(cfg object) *Size {
	if _, ok := cfg["width"]; !ok {
		return nil
	}
	return &Size{num(cfg["width"]), num(cfg["height"])}
}

// Stage describes the scene without exposing its mutable configuration.
type Stage struct {
	Viewport, MapSize                  *Size
	MapMode, CameraTarget, TilemapPath string
	Backdrops                          []*Backdrop
	DrawingOrder                       []Layer
}

// Layer identifies one sprite or monitor in drawing order.
type Layer struct {
	Name      string
	IsMonitor bool
}

func (g *GameProject) Stage() Stage {
	m := obj(g.stage, "map")
	stage := Stage{
		Viewport:     size(obj(g.stage, "run")),
		MapSize:      size(m),
		MapMode:      str(m, "mode"),
		CameraTarget: str(obj(g.stage, "camera"), "on"),
		TilemapPath:  str(g.stage, "tilemapPath"),
		Backdrops:    pictures(g.projectBase, "assets/", arr(g.stage, "backdrops"), func(a asset) *Backdrop { return &Backdrop{a} }),
	}
	for _, v := range arr(g.stage, "zorder") {
		if name, ok := v.(string); ok {
			stage.DrawingOrder = append(stage.DrawingOrder, Layer{Name: name})
		} else {
			stage.DrawingOrder = append(stage.DrawingOrder, Layer{Name: str(v.(object), "name"), IsMonitor: true})
		}
	}
	return stage
}

func (s *Sprite) PhysicsMode() string { return cmp.Or(str(s.config, "physicsMode"), "no") }
func (s *Sprite) CollisionPivot() (x, y float64) {
	pivot := obj(s.config, "collisionPivot")
	return num(pivot["x"]), num(pivot["y"])
}
func (s *Sprite) RotationStyle() string { return cmp.Or(str(s.config, "rotationStyle"), "normal") }

// Animation identifies an inclusive range of costumes and sound actions by name.
type Animation struct {
	Name, BuilderID           string
	FrameFrom, FrameTo        string
	FrameFPS                  float64
	OnStartSound, OnPlaySound string
}

func (s *Sprite) Animations() []Animation {
	records := obj(s.config, "fAnimations")
	out := make([]Animation, 0, len(records))
	for _, key := range slices.Sorted(maps.Keys(records)) {
		cfg := records[key].(object)
		fps := cmp.Or(num(cfg["frameFps"]), 25.0)
		out = append(out, Animation{
			Name:         key,
			BuilderID:    str(cfg, "builder_id"),
			FrameFrom:    str(cfg, "frameFrom"),
			FrameTo:      str(cfg, "frameTo"),
			FrameFPS:     fps,
			OnStartSound: str(obj(cfg, "onStart"), "play"),
			OnPlaySound:  str(obj(cfg, "onPlay"), "play"),
		})
	}
	return out
}

func (s *Sprite) Collision() (shape string, params []float64) {
	for _, n := range arr(s.config, "collisionShapeParams") {
		params = append(params, num(n))
	}
	return cmp.Or(str(s.config, "collisionShapeType"), "none"), params
}

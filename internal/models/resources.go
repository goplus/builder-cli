package models

import (
	"bytes"
	"cmp"
	"encoding/json"
	"fmt"
	"maps"
	"slices"
	"strconv"
)

// A lookup and a list entry share the resource even when a rename changes its key.
type resources map[string]*resource
type resource struct {
	name   string
	config object
	path   string
}

func (r *resource) Name() string              { return r.name }
func (r *resource) BuilderID() string         { return str(r.config, "builder_id") }
func (r *resource) RawConfig() map[string]any { return clone(r.config).(object) }

// Match GUI editor order, using name order to break ties for unlisted resources.
func list[T any](records resources, order []any, handle func(*resource) T) []T {
	names := slices.Sorted(maps.Keys(records))
	if len(order) > 0 {
		ranks := map[string]int{}
		for i, id := range order {
			ranks[id.(string)] = i + 1
		}
		rank := func(name string) int {
			if id, ok := records[name].config["builder_id"].(string); ok {
				return ranks[id]
			}
			return 0
		}
		slices.SortStableFunc(names, func(a, b string) int { return cmp.Compare(rank(a), rank(b)) })
	}
	out := make([]T, 0, len(names))
	for _, name := range names {
		out = append(out, handle(records[name]))
	}
	return out
}

type asset struct {
	*resource
	p *projectBase
}

// ProjectPath is relative to the owning project, even for embedded games.
func (a asset) ProjectPath() string { return a.path }

// Bytes returns a copy of the current media file.
func (a asset) Bytes() []byte       { return bytes.Clone(a.p.tree.files[a.p.file(a.path)]) }
func (a asset) replace(data []byte) { a.p.tree.files[a.p.file(a.path)] = bytes.Clone(data) }

type Backdrop struct{ asset }
type Costume struct{ asset }
type FontFamily struct{ asset }

func pictures[T any](p *projectBase, dir string, items []any, handle func(asset) T) []T {
	out := make([]T, 0, len(items))
	for _, item := range items {
		cfg := item.(object)
		r := &resource{name: str(cfg, "name"), config: cfg, path: dir + str(cfg, "path")}
		out = append(out, handle(asset{r, p}))
	}
	return out
}

func (s *Sprite) Costumes() []*Costume {
	return pictures(s.g.projectBase, resourceDir("sprites", s.name), arr(s.config, "costumes"), func(a asset) *Costume { return &Costume{a} })
}

func (g *GameProject) Sprites() []*Sprite {
	return list(g.sprites, arr(g.stage, "builder_spriteOrder"), func(r *resource) *Sprite { return &Sprite{g, r} })
}

func (g *GameProject) Fonts() []*FontFamily {
	return list(g.fonts, nil, func(r *resource) *FontFamily { return &FontFamily{asset{r, g.projectBase}} })
}

type Sound struct {
	asset
	game *GameProject
}

func (s *Sound) Rate() float64                  { return num(s.config["rate"]) }
func (s *Sound) SampleCount() float64           { return num(s.config["sampleCount"]) }
func (g *GameProject) sound(r *resource) *Sound { return &Sound{asset{r, g.projectBase}, g} }
func (g *GameProject) Sounds() []*Sound {
	return list(g.sounds, arr(g.stage, "builder_soundOrder"), g.sound)
}
func (g *GameProject) Sound(name string) (*Sound, error) {
	r, ok := g.sounds[name]
	if !ok {
		return nil, fmt.Errorf("sound %q not found", name)
	}
	return g.sound(r), nil
}

type Image struct{ asset }

func (l *PlaygroundLessonProject) image(r *resource) *Image { return &Image{asset{r, l.projectBase}} }
func (l *PlaygroundLessonProject) Images() []*Image         { return list(l.images, nil, l.image) }
func (l *PlaygroundLessonProject) Image(name string) (*Image, error) {
	r, ok := l.images[name]
	if !ok {
		return nil, fmt.Errorf("image %q not found", name)
	}
	return l.image(r), nil
}

// Replace updates image bytes in place without changing its name or path.
func (i *Image) Replace(data []byte) { i.replace(data) }

type Video struct{ asset }

func (l *PlaygroundLessonProject) video(r *resource) *Video { return &Video{asset{r, l.projectBase}} }
func (l *PlaygroundLessonProject) Videos() []*Video         { return list(l.videos, nil, l.video) }
func (l *PlaygroundLessonProject) Video(name string) (*Video, error) {
	r, ok := l.videos[name]
	if !ok {
		return nil, fmt.Errorf("video %q not found", name)
	}
	return l.video(r), nil
}

// Dimensions returns pixel dimensions, or (0, 0) when unknown.
func (v *Video) Dimensions() (width, height int) {
	width, _ = dimension(v.config["width"])
	height, _ = dimension(v.config["height"])
	return
}

// Replace changes the video and its dimensions together. Pass (0, 0) to
// clear stale dimensions when the new size is unknown.
func (v *Video) Replace(data []byte, width, height int) error {
	if width == 0 && height == 0 {
		delete(v.config, "width")
		delete(v.config, "height")
	} else if width > 0 && height > 0 {
		if w, h := v.Dimensions(); w != width || h != height {
			v.config["width"] = json.Number(strconv.Itoa(width))
			v.config["height"] = json.Number(strconv.Itoa(height))
		}
	} else {
		return fmt.Errorf("video %q: dimensions must both be positive or both zero", v.name)
	}
	v.replace(data)
	return nil
}

package models

import (
	"errors"
	"fmt"
	"maps"
	"path"
	"slices"
	"strings"
)

// Independent references can be checked together once their documents are valid.
type checks struct {
	file string
	errs []error
}

func (c *checks) report(pointer, format string, args ...any) {
	c.errs = append(c.errs, problem(c.file, pointer, format, args...))
}
func (c *checks) id(seen map[string]bool, cfg object, ptr string) {
	if id, ok := cfg["builder_id"].(string); ok {
		if seen[id] {
			c.report(ptr+"/builder_id", "duplicate builder_id %q", id)
		}
		seen[id] = true
	}
}
func (c *checks) pictures(p *projectBase, dir, key string, items []any) map[string]bool {
	names, ids := map[string]bool{}, map[string]bool{}
	for i, val := range items {
		cfg := val.(object)
		ptr := fmt.Sprintf("/%s/%d", key, i)
		name := str(cfg, "name")
		if names[name] {
			c.report(ptr+"/name", "duplicate image name %q", name)
		}
		names[name] = true
		c.id(ids, cfg, ptr)
		if err := p.asset(dir, str(cfg, "path")); err != nil {
			if _, ok := err.(Diagnostic); !ok {
				c.errs = append(c.errs, err)
				continue
			}
			c.report(ptr+"/path", "%v", err)
		}
	}
	return names
}
func (c *checks) fonts(g *GameProject, cfg object, ptr string) {
	for i, v := range arr(cfg, "fontPreferences") {
		if v != "default" && g.fonts[v.(string)] == nil {
			c.report(fmt.Sprintf("%s/fontPreferences/%d", ptr, i), "missing font %q", v)
		}
	}
}

func (g *GameProject) checkReferences() error {
	c := checks{file: g.file(stageFile)}
	for _, entry := range []struct {
		key     string
		records resources
	}{
		{"builder_spriteOrder", g.sprites}, {"builder_soundOrder", g.sounds},
	} {
		ids := map[string]bool{}
		for _, r := range entry.records {
			if id, ok := r.config["builder_id"].(string); ok {
				ids[id] = true
			}
		}
		for i, id := range arr(g.stage, entry.key) {
			if !ids[id.(string)] {
				c.report(fmt.Sprintf("/%s/%d", entry.key, i), "unknown ID %q", id)
			}
		}
	}
	if name := str(obj(g.stage, "camera"), "on"); name != "" && g.sprites[name] == nil {
		c.report("/camera/on", "unknown sprite %q", name)
	}
	monitors, ids := map[string]bool{}, map[string]bool{}
	for i, v := range arr(g.stage, "zorder") {
		ptr := fmt.Sprintf("/zorder/%d", i)
		if name, ok := v.(string); ok {
			if g.sprites[name] == nil {
				c.report(ptr, "unknown sprite %q", name)
			}
			continue
		}
		m := v.(object)
		name := str(m, "name")
		if monitors[name] {
			c.report(ptr+"/name", "duplicate monitor %q", name)
		}
		monitors[name] = true
		c.id(ids, m, ptr)
		if target := str(m, "target"); target != "" && g.sprites[target] == nil {
			c.report(ptr+"/target", "unknown target %q", target)
		}
		c.fonts(g, m, ptr)
	}
	c.fonts(g, g.stage, "")
	c.pictures(g.projectBase, "assets/", "backdrops", arr(g.stage, "backdrops"))
	if err := g.loadTilemaps(); err != nil {
		c.errs = append(c.errs, err)
	}
	for _, name := range slices.Sorted(maps.Keys(g.sprites)) {
		c.file = g.file(resourceDir("sprites", name) + indexFile)
		c.sprite(g, name, g.sprites[name].config)
	}
	return errors.Join(c.errs...)
}

// Tilemap data is opaque. Include the conventional runtime map collection
// and the selected map's own directory, even when it is outside that collection.
func (g *GameProject) loadTilemaps() error {
	p := g.projectBase
	tile := str(g.stage, "tilemapPath")
	prefix := p.file("assets/tilemaps/")
	selected := prefix
	if tile != "" {
		if path.Ext(tile) != ".json" {
			selected = p.file("assets/" + tile + "/")
			tile += "/tilemap.json"
		}
		if err := p.asset("assets/", tile); err != nil {
			return err
		}
	}
	for _, name := range p.tree.source.paths {
		if strings.HasPrefix(name, prefix) || strings.HasPrefix(name, selected) {
			if err := p.require(strings.TrimPrefix(name, p.root)); err != nil {
				return err
			}
		}
	}
	return nil
}

func (c *checks) sprite(g *GameProject, name string, cfg object) {
	costumes := c.pictures(g.projectBase, resourceDir("sprites", name), "costumes", arr(cfg, "costumes"))
	animations := obj(cfg, "fAnimations")
	ids := map[string]bool{}
	for _, key := range slices.Sorted(maps.Keys(animations)) {
		a := animations[key].(object)
		ptr := "/fAnimations/" + pointerToken(key)
		c.id(ids, a, ptr)
		for _, endpoint := range []string{"frameFrom", "frameTo"} {
			if !costumes[str(a, endpoint)] {
				c.report(ptr+"/"+endpoint, "unknown costume %q", a[endpoint])
			}
		}
		for _, action := range []string{"onStart", "onPlay"} {
			if o := obj(a, action); o != nil && g.sounds[str(o, "play")] == nil {
				c.report(ptr+"/"+action+"/play", "unknown sound %q", o["play"])
			}
		}
	}
	if v, ok := cfg["defaultAnimation"].(string); ok && animations[v] == nil {
		c.report("/defaultAnimation", "unknown animation %q", v)
	}
	bindings := obj(cfg, "animBindings")
	for _, key := range slices.Sorted(maps.Keys(bindings)) {
		if v := bindings[key].(string); animations[v] == nil {
			c.report("/animBindings/"+pointerToken(key), "unknown animation %q", v)
		}
	}
}

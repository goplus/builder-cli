package models

import (
	"fmt"
	"maps"
	"slices"
	"strings"
)

func checkID(seen map[string]bool, cfg object, where string) error {
	if id, ok := cfg["builder_id"].(string); ok {
		if seen[id] {
			return fmt.Errorf("%s: duplicate builder_id %q", where, id)
		}
		seen[id] = true
	}
	return nil
}
func (g *Game) pictures(dir string, items []any) (map[string]int, error) {
	positions := map[string]int{}
	ids := map[string]bool{}
	for i, val := range items {
		cfg := val.(object)
		name := str(cfg, "name")
		if _, dup := positions[name]; dup {
			return nil, fmt.Errorf("%s: duplicate image name %q", dir, name)
		}
		positions[name] = i
		if err := checkID(ids, cfg, dir+name); err != nil {
			return nil, err
		}
		if err := g.p.asset(dir, str(cfg, "path")); err != nil {
			return nil, err
		}
	}
	return positions, nil
}

func (g *Game) checkReferences() error {
	stage := g.p.file(stageFile)
	for _, entry := range []struct {
		key     string
		records map[string]object
	}{
		{"builder_spriteOrder", g.sprites}, {"builder_soundOrder", g.sounds},
	} {
		ids := map[string]bool{}
		for _, cfg := range entry.records {
			if id, ok := cfg["builder_id"].(string); ok {
				ids[id] = true
			}
		}
		for i, id := range arr(g.stage, entry.key) {
			if !ids[id.(string)] {
				return fmt.Errorf("%s#/%s/%d: unknown ID %q", stage, entry.key, i, id)
			}
		}
	}
	if name := str(obj(g.stage, "camera"), "on"); name != "" && g.sprites[name] == nil {
		return fmt.Errorf("%s#/camera/on: unknown sprite %q", stage, name)
	}
	monitors, ids := map[string]bool{}, map[string]bool{}
	for i, v := range arr(g.stage, "zorder") {
		where := fmt.Sprintf("%s#/zorder/%d", stage, i)
		if name, ok := v.(string); ok {
			if g.sprites[name] == nil {
				return fmt.Errorf("%s: unknown sprite %q", where, name)
			}
			continue
		}
		m := v.(object)
		name := str(m, "name")
		if monitors[name] {
			return fmt.Errorf("%s: duplicate monitor %q", where, name)
		}
		monitors[name] = true
		if err := checkID(ids, m, where); err != nil {
			return err
		}
		if target := str(m, "target"); target != "" && g.sprites[target] == nil {
			return fmt.Errorf("%s: unknown target %q", where, target)
		}
		if err := g.checkFonts(m, where); err != nil {
			return err
		}
	}
	if err := g.checkFonts(g.stage, stage); err != nil {
		return err
	}
	if _, err := g.pictures("assets/", arr(g.stage, "backdrops")); err != nil {
		return err
	}
	if tile := str(g.stage, "tilemapPath"); tile != "" {
		if !strings.HasSuffix(tile, ".json") {
			tile += "/tilemap.json"
		}
		if err := g.p.asset("assets/", tile); err != nil {
			return err
		}
	}
	for _, name := range slices.Sorted(maps.Keys(g.sprites)) {
		if err := g.checkSprite(name, g.sprites[name]); err != nil {
			return fmt.Errorf("%s: %w", g.p.file(resourceDir("sprites", name)+indexFile), err)
		}
	}
	return nil
}
func (g *Game) checkFonts(cfg object, where string) error {
	for i, v := range arr(cfg, "fontPreferences") {
		if v != "default" && g.fonts[v.(string)] == nil {
			return fmt.Errorf("%s#/fontPreferences/%d: missing font %q", where, i, v)
		}
	}
	return nil
}
func (g *Game) checkSprite(name string, cfg object) error {
	positions, err := g.pictures(resourceDir("sprites", name), arr(cfg, "costumes"))
	if err != nil {
		return err
	}
	animations := obj(cfg, "fAnimations")
	ids := map[string]bool{}
	for _, key := range slices.Sorted(maps.Keys(animations)) {
		a := animations[key].(object)
		if err := checkID(ids, a, key); err != nil {
			return err
		}
		for _, endpoint := range []string{"frameFrom", "frameTo"} {
			if _, ok := positions[str(a, endpoint)]; !ok {
				return fmt.Errorf("animation %q: unknown %s costume %q", key, endpoint, a[endpoint])
			}
		}
		for _, action := range []string{"onStart", "onPlay"} {
			if o := obj(a, action); o != nil && g.sounds[str(o, "play")] == nil {
				return fmt.Errorf("animation %q: unknown sound %q", key, o["play"])
			}
		}
	}
	if v, ok := cfg["defaultAnimation"].(string); ok && animations[v] == nil {
		return fmt.Errorf("unknown defaultAnimation %q", v)
	}
	for key, v := range obj(cfg, "animBindings") {
		if animations[v.(string)] == nil {
			return fmt.Errorf("animBindings.%s: unknown animation %q", key, v)
		}
	}
	return nil
}

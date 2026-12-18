package models

import (
	"encoding/json"
	"errors"
	"fmt"
	"math/big"
	"strconv"
)

// Only convert numbers consumed by typed views. Unknown extension values
// remain json.Number, including values outside the float64 range.
func checkNumbers(file, schema string, cfg object) error {
	var errs []error
	check := func(ptr string, v any) {
		if n, ok := v.(json.Number); ok {
			if _, err := n.Float64(); err != nil {
				errs = append(errs, problem(file, ptr, "number outside float64 range"))
			}
		}
	}
	switch schema {
	case "game/index":
		for _, key := range []string{"run", "map"} {
			size := obj(cfg, key)
			check("/"+key+"/width", size["width"])
			check("/"+key+"/height", size["height"])
		}
	case "game/sprite":
		check("/x", cfg["x"])
		check("/y", cfg["y"])
		pivot := obj(cfg, "collisionPivot")
		check("/collisionPivot/x", pivot["x"])
		check("/collisionPivot/y", pivot["y"])
		for i, v := range arr(cfg, "collisionShapeParams") {
			check(fmt.Sprintf("/collisionShapeParams/%d", i), v)
		}
		for name, v := range obj(cfg, "fAnimations") {
			check("/fAnimations/"+pointerToken(name)+"/frameFps", v.(object)["frameFps"])
		}
	case "game/sound":
		check("/rate", cfg["rate"])
		check("/sampleCount", cfg["sampleCount"])
	case "playground-lesson/video":
		for _, key := range []string{"width", "height"} {
			if v, ok := cfg[key]; ok {
				if _, ok := dimension(v); !ok {
					errs = append(errs, problem(file, "/"+key, "dimension outside int range"))
				}
			}
		}
	}
	return errors.Join(errs...)
}

// JSON Schema integers can use decimal or exponent notation.
func dimension(v any) (int, bool) {
	n, ok := v.(json.Number)
	if !ok {
		return 0, false
	}
	if i, err := strconv.Atoi(n.String()); err == nil {
		return i, true
	}
	r, ok := new(big.Rat).SetString(n.String())
	if !ok || !r.IsInt() || r.Num().BitLen() >= strconv.IntSize {
		return 0, false
	}
	return int(r.Num().Int64()), true
}

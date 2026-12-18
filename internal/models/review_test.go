package models

import (
	"errors"

	"os"
	"path/filepath"
	"testing"
)

func TestPreviewRechecksExternalChanges(t *testing.T) {
	dir := writeDir(t, sample(t).gameFiles())
	d, err := OpenDir(dir)
	must(t, err)
	g := d.Project().(*GameProject)
	must(t, g.SetScript("edit"))
	_, err = d.Preview()
	must(t, err)
	file := filepath.Join(dir, "main.spx")
	must(t, os.WriteFile(file, []byte("external"), 0644))
	_, err = d.Preview()
	checkConflict(t, d.Save(), "main.spx")
	_, err = d.Preview()
	checkConflict(t, err, "main.spx")
}

func checkConflict(t *testing.T, err error, path string) {
	t.Helper()
	var conflict *ConflictError
	if !errors.As(err, &conflict) || conflict.Path != path {
		t.Fatalf("expected conflict at %s, got %v", path, err)
	}
}

func TestTypedNumberRange(t *testing.T) {
	files := sample(t).gameFiles()
	const hero = "assets/sprites/Hero/index.json"
	files[hero] = []byte(`{"builder_id":"spr-17","x":1e309,"extension":1e309}`)
	issues, err := Check(files)
	must(t, err)
	if len(issues) != 1 || issues[0].Path != hero || issues[0].Pointer != "/x" {
		t.Fatalf("unexpected diagnostics %v", issues)
	}
	if _, err := Load(files); err == nil {
		t.Fatal("accepted overflowing x")
	}
	files[hero] = []byte(`{"builder_id":"spr-17","extension":1e309}`)
	equal(t, snapshot(t, load(t, files)), files)
}

func TestZeroFPS(t *testing.T) {
	files := sample(t).gameFiles()
	files["assets/sprites/Hero/index.json"] = []byte(`{"builder_id":"spr-17","costumes":[{"name":"a","path":"a.svg"}],"fAnimations":{"idle":{"frameFrom":"a","frameTo":"a","frameFps":0}}}`)
	files["assets/sprites/Hero/a.svg"] = []byte("image")
	p := load(t, files)
	g := p.(*GameProject)
	equal(t, g.Sprites()[0].Animations()[0].FrameFPS, 25.0)
	equal(t, snapshot(t, p), files)
}

func TestInvalidTextEdit(t *testing.T) {
	p := load(t, sample(t).gameFiles())
	if p.SetDescription("a\xff") == nil {
		t.Fatal("accepted invalid UTF-8")
	}
	equal(t, p.Metadata().Description, "")
	if p.SetExtraSettings(object{"extension": []any{"bad\xff"}}) == nil {
		t.Fatal("accepted invalid settings")
	}
}

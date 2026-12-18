package models

import (
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"testing"
)

func TestDirectoryProjectFiles(t *testing.T) {
	files := sample(t).gameFiles()
	files["builder-thumbnail.png"] = []byte("thumb")
	files["builder-ai-description.md"] = []byte("summary")
	files["builder-ai-description.hash"] = []byte("hash")
	files["assets/sounds/pop/index.json"] = []byte(`{"path":"clips/bell.wav"}`)
	files["assets/sounds/pop/clips/bell.wav"] = []byte("sound")
	files["assets/fonts/Mono/index.json"] = []byte(`{"faces":[{"path":"mono.ttf"}]}`)
	files["assets/fonts/Mono/mono.ttf"] = []byte("font")
	dir := writeDir(t, files)
	for _, name := range []string{".env", "notes.md", "draft.spx", "assets/sounds/pop/notes.md", "assets/sprites/Hero/.DS_Store"} {
		must(t, os.WriteFile(filepath.Join(dir, name), []byte("private"), 0600))
	}
	d, err := OpenDir(dir)
	must(t, err)
	meta := d.Project().Metadata()
	equal(t, meta.AIDescription, "summary")
	equal(t, meta.AIDescriptionHash, "hash")
	equal(t, string(meta.Thumbnail), "thumb")
	meta.Thumbnail[0] = 'X'
	equal(t, snapshot(t, d.Project()), files)
	equal(t, snapshot(t, archive(t, d.Project())), files)
	must(t, d.Project().(*GameProject).RenameSound("pop", "bell"))
	must(t, d.Save())
	b, err := os.ReadFile(filepath.Join(dir, "assets/sounds/pop/notes.md"))
	must(t, err)
	equal(t, string(b), "private")
}

func TestResourceViews(t *testing.T) {
	files := sample(t).gameFiles()
	files[stageFile] = []byte(`{"run":{"width":640,"height":360},"builder_spriteOrder":["z","spr-17"],"zorder":["Hero","Zed"],"camera":{"on":"Hero"}}`)
	files["assets/sprites/Zed/index.json"] = []byte(`{"builder_id":"z","collisionPivot":{"y":3}}`)
	files["assets/sprites/Other/index.json"] = []byte("{}")
	p := load(t, files)
	g := p.(*GameProject)
	stage := g.Stage()
	equal(t, stage.DrawingOrder, []Layer{{Name: "Hero"}, {Name: "Zed"}})
	equal(t, stage.CameraTarget, "Hero")
	equal(t, stage.Viewport, &Size{640, 360})
	if stage.MapSize != nil {
		t.Fatal("invented map dimensions")
	}
	sprites := g.Sprites()
	equal(t, []string{sprites[0].Name(), sprites[1].Name(), sprites[2].Name()}, []string{"Other", "Zed", "Hero"})
	zed := sprites[1]
	equal(t, zed.PhysicsMode(), "no")
	equal(t, zed.RotationStyle(), "normal")
	x, y := zed.CollisionPivot()
	equal(t, x, 0.0)
	equal(t, y, 3.0)
	shape, params := zed.Collision()
	equal(t, shape, "none")
	must(t, zed.SetScript(zed.Script()))
	must(t, zed.SetCollision(shape, params...))
	equal(t, snapshot(t, p), files)
	must(t, zed.MoveTo(9, 8))
	must(t, zed.SetCollision("rect", 3, 4))
	byName, err := g.Sprite("Zed")
	must(t, err)
	x, y = byName.Position()
	equal(t, x, 9.0)
	equal(t, y, 8.0)
	shape, params = byName.Collision()
	equal(t, shape, "rect")
	equal(t, params, []float64{3, 4})
}

func TestDiagnostics(t *testing.T) {
	files := sample(t).gameFiles()
	issues, err := Check(files)
	must(t, err)
	equal(t, issues, []Diagnostic{})
	files[stageFile] = []byte(`{"camera":{"on":"Ghost"},"zorder":["Missing"]}`)
	dir := writeDir(t, files)
	issues, err = CheckDir(dir)
	must(t, err)
	equal(t, len(issues), 2)
	equal(t, issues[0].Path, stageFile)
	equal(t, issues[0].Pointer, "/camera/on")
	equal(t, issues[1].Pointer, "/zorder/0")
	if _, err = OpenDir(dir); err == nil {
		t.Fatal("opened invalid project for editing")
	}
	if _, err = CheckDir(filepath.Join(dir, "missing")); err == nil {
		t.Fatal("expected filesystem error")
	}
	files[stageFile] = []byte(`{"run":{"width":1}}`)
	files["assets/sprites/Hero/index.json"] = []byte(`{"x":"oops"}`)
	issues, err = Check(files)
	must(t, err)
	equal(t, len(issues), 2)
	equal(t, issues[0].Pointer, "/run")
	equal(t, issues[1].Pointer, "/x")
	files[stageFile] = []byte("{}")
	files["assets/sprites/Hero/index.json"] = []byte(`{"fAnimations":{"a~/b":{"frameFrom":"bad","frameTo":"missing"}}}`)
	issues, err = Check(files)
	must(t, err)
	equal(t, len(issues), 2)
	equal(t, issues[0].Pointer, "/fAnimations/a~0~1b/frameFrom")
}

func TestLocalTilemaps(t *testing.T) {
	for _, tile := range []string{"old.json", "levels/one"} {
		files := sample(t).gameFiles()
		files[stageFile] = raw(object{"tilemapPath": tile})
		files["assets/tilemaps/texture.png"] = []byte("opaque")
		if tile == "old.json" {
			files["assets/old.json"] = []byte("{}")
		} else {
			files["assets/levels/one/tilemap.json"] = []byte("{}")
			files["assets/levels/one/decorator.json"] = []byte("{}")
		}
		d, err := OpenDir(writeDir(t, files))
		must(t, err)
		equal(t, snapshot(t, archive(t, d.Project())), files)
	}
}

func TestEmbeddedDirectory(t *testing.T) {
	f := sample(t)
	files := Files{
		metadataFile: []byte(`{"type":"playground-lesson"}`),
		indexFile:    raw(f.Playground.Config),
		programFile:  []byte(f.Playground.Code),
	}
	for name, b := range f.gameFiles() {
		files["exercise/"+name] = b
	}
	dir := writeDir(t, files)
	must(t, os.WriteFile(filepath.Join(dir, "exercise", "notes.md"), []byte("private"), 0600))
	d, err := OpenDir(dir)
	must(t, err)
	g := d.Project().(*PlaygroundLessonProject).Embedded()
	must(t, g.Sprites()[0].MoveTo(8, 7))
	changes, err := d.Preview()
	must(t, err)
	equal(t, changes, Changes{Modified: []string{"exercise/assets/sprites/Hero/index.json"}})
	must(t, d.Save())
	inner := d.Project().(*PlaygroundLessonProject).Embedded()
	standalone, err := OpenDir(filepath.Join(dir, "exercise"))
	must(t, err)
	equal(t, snapshot(t, archive(t, inner)), snapshot(t, standalone.Project()))
	must(t, os.WriteFile(filepath.Join(dir, "exercise", stageFile), []byte(`{"zorder":["bad"]}`), 0644))
	issues, err := CheckDir(dir)
	must(t, err)
	equal(t, len(issues), 1)
	equal(t, issues[0].Path, "exercise/"+stageFile)
	equal(t, issues[0].Pointer, "/zorder/0")
}

func TestSoundRenameConflict(t *testing.T) {
	files := sample(t).gameFiles()
	files["assets/sounds/pop/index.json"] = []byte(`{"path":"sample.wav"}`)
	files["assets/sounds/pop/sample.wav"] = []byte("sound")
	files["assets/sounds/ding/sample.wav"] = []byte("private")
	dir := writeDir(t, files)
	d, err := OpenDir(dir)
	must(t, err)
	g := d.Project().(*GameProject)
	must(t, g.RenameSound("pop", "ding"))
	_, err = d.Preview()
	for _, conflict := range []error{err, d.Save()} {
		checkConflict(t, conflict, "assets/sounds/ding/sample.wav")
		if !errors.Is(conflict, fs.ErrExist) {
			t.Fatal(conflict)
		}
	}
	for name, want := range files {
		data, err := os.ReadFile(filepath.Join(dir, name))
		must(t, err)
		equal(t, data, want)
	}
}

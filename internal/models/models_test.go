package models

import (
	"archive/zip"
	"bytes"
	"encoding/json"
	"maps"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"

	"github.com/goplus/builder/project-spec/tests"
)

func must(t *testing.T, err error) {
	t.Helper()
	if err != nil {
		t.Fatal(err)
	}
}
func equal(t *testing.T, got, want any) {
	t.Helper()
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("got %#v, want %#v", got, want)
	}
}
func raw(o any) []byte {
	data, err := json.Marshal(o)
	if err != nil {
		panic(err)
	}
	return data
}
func load(t *testing.T, files Files) Project {
	t.Helper()
	p, err := Load(files)
	must(t, err)
	return p
}
func snapshot(t *testing.T, p Project) Files {
	t.Helper()
	files, err := p.Files()
	must(t, err)
	return files
}
func archive(t *testing.T, p Project) Project {
	t.Helper()
	var b bytes.Buffer
	must(t, p.WriteXBP(&b))
	q, err := ReadXBP(bytes.NewReader(b.Bytes()), int64(b.Len()))
	must(t, err)
	return q
}
func TestSharedSchemas(t *testing.T) {
	data, err := tests.Fixtures.ReadFile("cases.json")
	must(t, err)
	var cases []struct {
		Schema string
		Valid  bool
		Value  json.RawMessage
	}
	must(t, json.Unmarshal(data, &cases))
	for _, c := range cases {
		t.Run(c.Schema, func(t *testing.T) {
			v, err := decode(c.Value)
			must(t, err)
			if err = validate(c.Schema, v); (err == nil) != c.Valid {
				t.Fatalf("%s: expected valid=%t, error=%v", c.Value, c.Valid, err)
			}
		})
	}
}

type fixture struct {
	Game struct {
		Stage, Sprite, ExpectedSprite object
		EditX                         float64
		Animation                     struct {
			Sprite, Sound, Expected object
			RenameTo                string
		}
	}
	Guided struct {
		Config object
		Prompt string
	}
	Playground struct {
		Config, EmbeddedMetadata, Video object
		Code                            string
	}
}

func sample(t *testing.T) fixture {
	data, err := tests.Fixtures.ReadFile("roundtrip.json")
	must(t, err)
	var f fixture
	must(t, json.Unmarshal(data, &f))
	return f
}
func (f fixture) gameFiles() Files {
	return Files{metadataFile: raw(f.Playground.EmbeddedMetadata), stageFile: raw(f.Game.Stage), "assets/sprites/Hero/index.json": raw(f.Game.Sprite), "main.spx": []byte("run\n"), "Hero.spx": []byte("// Hero\n")}
}
func TestSharedRoundTrip(t *testing.T) {
	f := sample(t)
	guided := load(t, Files{metadataFile: []byte(`{"type":"guided-lesson"}`), indexFile: raw(f.Guided.Config), promptFile: []byte(f.Guided.Prompt)})
	lesson := archive(t, guided).(*GuidedLessonProject)
	equal(t, lesson.Prompt(), f.Guided.Prompt)
	equal(t, lesson.Entrypoint(), f.Guided.Config["entrypoint"])
	must(t, lesson.SetEntrypoint("/start"))
	must(t, lesson.SetPrompt("**next**\n\n"))
	edited := archive(t, lesson).(*GuidedLessonProject)
	equal(t, edited.Entrypoint(), "/start")
	equal(t, edited.Prompt(), "**next**\n\n")

	pl := f.Playground
	prefix := str(obj(pl.Config, "project"), "root") + "/"
	video := "assets/videos/intro/"
	files := Files{metadataFile: []byte(`{"type":"playground-lesson"}`), indexFile: raw(pl.Config), programFile: []byte(pl.Code), video + indexFile: raw(pl.Video), video + str(pl.Video, "path"): {0, 1, 2}, "notes.md": []byte("keep me")}
	for k, v := range f.gameFiles() {
		files[prefix+k] = v
	}
	p := load(t, files)
	l := p.(*PlaygroundLessonProject)
	equal(t, snapshot(t, l.Embedded()), f.gameFiles())
	for _, game := range []*GameProject{l.Embedded(), load(t, f.gameFiles()).(*GameProject)} {
		hero, err := game.Sprite("Hero")
		must(t, err)
		x, y := hero.Position()
		equal(t, x, f.Game.Sprite["x"])
		must(t, hero.MoveTo(f.Game.EditX, y))
		reopened := archive(t, game).(*GameProject)
		h, err := reopened.Sprite("Hero")
		must(t, err)
		equal(t, string(raw(h.RawConfig())), string(raw(f.Game.ExpectedSprite)))
		equal(t, reopened.RawStage()["builder_spriteOrder"], f.Game.Stage["builder_spriteOrder"])
	}
	after := snapshot(t, archive(t, p))
	equal(t, diff(files, after), Changes{Modified: []string{prefix + "assets/sprites/Hero/index.json"}})
	must(t, l.SetInEditorPath("/new"))
	must(t, l.SetCopilotContext("explain"))
	must(t, l.SetProgram("new\n"))
	must(t, l.Embedded().SetDisplayName("Edited game"))
	reloaded := archive(t, p).(*PlaygroundLessonProject)
	equal(t, reloaded.InEditorPath(), "/new")
	equal(t, reloaded.CopilotContext(), "explain")
	equal(t, reloaded.Program(), "new\n")
	equal(t, reloaded.Embedded().Metadata().DisplayName, "Edited game")
	equal(t, reloaded.Embedded().Metadata().ExtraSettings, pl.EmbeddedMetadata["extraSettings"])
	videoInfo := reloaded.Videos()[0]
	equal(t, videoInfo.Name(), "intro")
	w, h := videoInfo.Dimensions()
	equal(t, w, 640)
	equal(t, h, 360)
	equal(t, reloaded.Embedded().Type(), GameType)
	equal(t, reloaded.Metadata().DisplayName, "")
}

func TestRenameSound(t *testing.T) {
	f := sample(t)
	a := f.Game.Animation
	files := f.gameFiles()
	maps.Copy(f.Game.Sprite, a.Sprite)
	files["assets/sprites/Hero/index.json"] = raw(f.Game.Sprite)
	files["assets/sprites/Hero/frame.svg"] = []byte("image")
	dir := "assets/sounds/boing/"
	files[dir+indexFile] = raw(a.Sound)
	files[dir+"spring.wav"] = []byte("audio")
	files[dir+"notes"] = []byte("keep")
	p := load(t, files)
	g := p.(*GameProject)
	if g.RenameSound("boing", "../escape") == nil {
		t.Fatal("invalid name accepted")
	}
	must(t, g.RenameSound("boing", a.RenameTo))
	q := archive(t, p)
	h, err := q.(*GameProject).Sprite("Hero")
	must(t, err)
	equal(t, string(raw(obj(h.RawConfig(), "fAnimations")["jump"])), string(raw(a.Expected)))
	got := snapshot(t, q)
	equal(t, got[dir+"notes"], files[dir+"notes"])
	equal(t, got["assets/sounds/bounce/spring.wav"], []byte("audio"))
	equal(t, q.(*GameProject).Sounds()[0].BuilderID(), a.Sound["builder_id"])
}

func writeDir(t *testing.T, files Files) string {
	dir := t.TempDir()
	for name, b := range files {
		file := filepath.Join(dir, name)
		must(t, os.MkdirAll(filepath.Dir(file), 0755))
		must(t, os.WriteFile(file, b, 0644))
	}
	return dir
}
func TestLocalEdits(t *testing.T) {
	files := sample(t).gameFiles()
	const hero = "assets/sprites/Hero/index.json"
	files[hero] = []byte("{\n \"x\":5, \"builder_id\":\"spr-17\", \"extension\":9007199254740993 }\n")
	files["notes.md"] = []byte("untouched\n")
	dir := writeDir(t, files)
	delete(files, "notes.md") // Local notes are not part of the portable snapshot.
	d, err := OpenDir(dir)
	must(t, err)
	changes, err := d.Preview()
	must(t, err)
	equal(t, changes, Changes{})
	must(t, d.Save())
	equal(t, snapshot(t, d.Project()), files)
	g := d.Project().(*GameProject)
	h, err := g.Sprite("Hero")
	must(t, err)
	must(t, h.MoveTo(12, 5))
	must(t, h.SetCollision("rect", 10, 20))
	if h.SetCollision("polygon", 1, 2) == nil {
		t.Fatal("accepted malformed polygon")
	}
	changes, err = d.Preview()
	must(t, err)
	equal(t, changes, Changes{Modified: []string{hero}})
	must(t, d.Save())
	must(t, d.Save())
	again, err := OpenDir(dir)
	must(t, err)
	updated := snapshot(t, again.Project())
	equal(t, diff(files, updated), changes)
	if !bytes.Contains(updated[hero], []byte("9007199254740993")) {
		t.Fatal("lost precision")
	}
	must(t, os.WriteFile(filepath.Join(dir, hero), []byte("external"), 0644))
	must(t, h.MoveTo(20, 8))
	must(t, g.SetScript("changed"))
	if err = d.Save(); err == nil {
		t.Fatal("overwrote external edit")
	}
	data, err := os.ReadFile(filepath.Join(dir, "main.spx"))
	must(t, err)
	equal(t, data, files["main.spx"])
}

func TestInvalidInput(t *testing.T) {
	for _, tc := range []struct{ name, data, problem string }{
		{metadataFile, `{"type":"game","type":"game"}`, "duplicate key"},
		{stageFile, `{"zorder":["Ghost"]}`, "#/zorder/0"},
		{stageFile, `{"builder_spriteOrder":["unknown"]}`, "unknown ID"},
		{stageFile, `{"camera":{"on":"Ghost"}}`, "camera/on"},
		{stageFile, `{"backdrops":[{"name":"sky","path":"../secret"}]}`, "invalid asset path"},
		{"assets/sprites/Hero/index.json", `{"x":false}`, "index.json"},
		{"assets/sprites/Bad-Name/index.json", "{}", "invalid sprite"},
		{"assets/sprites/Duplicate/index.json", `{"builder_id":"spr-17"}`, "duplicate builder_id"},
		{"assets/sounds/pop/index.json", `{"path":"gone.wav"}`, "gone.wav"},
		{"assets/sprites/error/index.json", "{}", "invalid sprite"},
		{"assets/sounds/pop/index.json", `{"path":"index.json"}`, "invalid asset path"},
		{"main.spx", string([]byte{255}), "invalid UTF-8"},
		{"../bad", "", "invalid project path"},
	} {
		files := sample(t).gameFiles()
		files[tc.name] = []byte(tc.data)
		if _, err := Load(files); err == nil || !strings.Contains(err.Error(), tc.problem) {
			t.Errorf("want %s, got %v", tc.problem, err)
		}
	}
}
func TestRejectInvalidArchives(t *testing.T) {
	for entry, problem := range map[string]string{"../bad": "invalid archive path", metadataFile: "duplicate"} {
		var b bytes.Buffer
		w := zip.NewWriter(&b)
		for _, name := range []string{metadataFile, entry} {
			dst, err := w.Create(name)
			must(t, err)
			_, err = dst.Write([]byte(`{"type":"game"}`))
			must(t, err)
		}
		must(t, w.Close())
		if _, err := ReadXBP(bytes.NewReader(b.Bytes()), int64(b.Len())); err == nil || !strings.Contains(err.Error(), problem) {
			t.Fatalf("%s: %v", entry, err)
		}
	}
}

func TestReadXBPTotalSizeLimit(t *testing.T) {
	var b bytes.Buffer
	w := zip.NewWriter(&b)
	dst, err := w.Create(metadataFile)
	must(t, err)
	_, err = dst.Write([]byte(`{"type":"game"}`))
	must(t, err)
	// Declare a second entry that fits alone but exceeds the remaining
	// budget. ReadXBP must reject it before reading its payload.
	_, err = w.CreateRaw(&zip.FileHeader{Name: "media", UncompressedSize64: maxXBPBytes})
	must(t, err)
	must(t, w.Close())
	_, err = ReadXBP(bytes.NewReader(b.Bytes()), int64(b.Len()))
	if err == nil || !strings.Contains(err.Error(), "exceeds byte limit at media") {
		t.Fatalf("expected cumulative size error, got %v", err)
	}
}

func TestLocalRename(t *testing.T) {
	files := sample(t).gameFiles()
	files["assets/sounds/pop/index.json"] = []byte(`{"path":"audio/pop.wav"}`)
	files["assets/sounds/pop/audio/pop.wav"] = []byte("sound")
	dir := writeDir(t, files)
	d, err := OpenDir(dir)
	must(t, err)
	must(t, d.Project().(*GameProject).RenameSound("pop", "bell"))
	must(t, d.Save())
	again, err := OpenDir(dir)
	must(t, err)
	equal(t, snapshot(t, again.Project()), snapshot(t, d.Project()))
	equal(t, again.Project().(*GameProject).Sounds()[0].Name(), "bell")
}
func TestMetadata(t *testing.T) {
	p := load(t, sample(t).gameFiles())
	must(t, p.SetDisplayName("Sky"))
	settings := object{"artStyle": "pixel-art"}
	must(t, p.SetExtraSettings(settings))
	settings["artStyle"] = "bad"
	if p.SetExtraSettings(settings) == nil {
		t.Fatal("accepted invalid settings")
	}
	p.Metadata().ExtraSettings["artStyle"] = "bad"
	meta := archive(t, p).Metadata()
	equal(t, meta.DisplayName, "Sky")
	equal(t, meta.ExtraSettings["artStyle"], "pixel-art")
}

package models_test

import (
	"testing"

	"github.com/goplus/builder-cli/internal/models"
)

func TestResourceHandles(t *testing.T) {
	must := func(err error) {
		t.Helper()
		if err != nil {
			t.Fatal(err)
		}
	}
	p, err := models.Load(models.Files{
		"builder-meta.json":                       []byte(`{"type":"playground-lesson"}`),
		"index.json":                              []byte(`{"project":{"type":"spx","root":"exercise"},"inEditorPath":"","copilotContext":""}`),
		"main_course.gox":                         []byte(`playVideo "intro"`),
		"exercise/builder-meta.json":              []byte(`{"type":"game","displayName":"Exercise"}`),
		"exercise/assets/index.json":              []byte("{}"),
		"exercise/assets/sounds/pop/index.json":   []byte(`{"builder_id":"s","path":"nested/a.wav"}`),
		"exercise/assets/sounds/pop/nested/a.wav": []byte("audio"),
		"assets/videos/intro/index.json":          []byte(`{"path":"a.mp4","width":640.0,"height":36e1}`),
		"assets/videos/intro/a.mp4":               []byte("original"),
		"assets/images/cover/index.json":          []byte(`{"path":"cover.png"}`),
		"assets/images/cover/cover.png":           []byte("cover"),
	})
	must(err)
	lesson := p.(*models.PlaygroundLessonProject)
	g := lesson.Embedded()
	if g.Metadata().DisplayName != "Exercise" || g.Root() != "exercise/" {
		t.Fatal("wrong game project")
	}
	listed := g.Sounds()[0]
	sound, err := g.Sound("pop")
	must(err)
	sound.Bytes()[0] = 'X'
	sound.RawConfig()["builder_id"] = "other"
	must(sound.Rename("ding"))
	if _, err := g.Sound("pop"); err == nil {
		t.Fatal("old name still resolves")
	}
	const path = "assets/sounds/ding/nested/a.wav"
	if listed.Name() != "ding" || listed.BuilderID() != "s" || listed.ProjectPath() != path || string(listed.Bytes()) != "audio" {
		t.Fatal("stale or aliased sound")
	}
	gameFiles, err := g.Files()
	must(err)
	if string(gameFiles[path]) != "audio" {
		t.Fatal("wrong embedded asset path")
	}

	video, err := lesson.Video("intro")
	must(err)
	if video.Replace([]byte("bad"), 100, 0) == nil {
		t.Fatal("accepted partial dimensions")
	}
	if w, h := video.Dimensions(); w != 640 || h != 360 || string(video.Bytes()) != "original" {
		t.Fatal("failed replacement changed video")
	}
	must(video.Replace([]byte("unknown"), 0, 0))
	if w, h := lesson.Videos()[0].Dimensions(); w != 0 || h != 0 {
		t.Fatal("stale dimensions")
	}
	must(video.Replace([]byte("new"), 800, 600))
	image, err := lesson.Image("cover")
	must(err)
	data := []byte("updated")
	image.Replace(data)
	data[0] = 'X'
	files, err := p.Files()
	must(err)
	reopened, err := models.Load(files)
	must(err)
	l := reopened.(*models.PlaygroundLessonProject)
	v := l.Videos()[0]
	if w, h := v.Dimensions(); w != 800 || h != 600 || string(v.Bytes()) != "new" || string(l.Images()[0].Bytes()) != "updated" || string(files["main_course.gox"]) != `playVideo "intro"` {
		t.Fatal("media round trip failed")
	}
}

func TestLoadInvalidProjectReturnsNil(t *testing.T) {
	for _, kind := range []string{"game", "guided-lesson", "playground-lesson"} {
		t.Run(kind, func(t *testing.T) {
			p, err := models.Load(models.Files{
				"builder-meta.json": []byte(`{"type":"` + kind + `"}`),
				"index.json":        []byte(`{"entrypoint":"/editor"}`),
			})
			if err == nil || p != nil {
				t.Fatalf("expected nil project and an error, got %T, %v", p, err)
			}
		})
	}
}

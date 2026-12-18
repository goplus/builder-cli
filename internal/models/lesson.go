package models

import (
	"errors"
	"strings"
	"unicode/utf8"
)

const (
	indexFile   = "index.json"
	promptFile  = "prompt.md"
	programFile = "main_course.gox"
)

func (p *projectBase) requireText(name string) error {
	if err := p.require(name); err != nil {
		return err
	}
	if !utf8.Valid(p.tree.files[p.file(name)]) {
		return problem(p.file(name), "", "invalid UTF-8")
	}
	return nil
}

// GuidedLessonProject combines an initial XBuilder route and verbatim Markdown.
type GuidedLessonProject struct {
	*projectBase
	config object
}

func loadGuided(p *projectBase) (*GuidedLessonProject, error) {
	cfg, err := p.doc(indexFile, "guided-lesson/index")
	if err != nil {
		return nil, err
	}
	return &GuidedLessonProject{p, cfg}, p.requireText(promptFile)
}
func (l *GuidedLessonProject) Entrypoint() string { return l.config["entrypoint"].(string) }
func (l *GuidedLessonProject) SetEntrypoint(s string) error {
	return setString(l.config, "entrypoint", s)
}
func (l *GuidedLessonProject) Prompt() string           { return l.text(promptFile) }
func (l *GuidedLessonProject) SetPrompt(s string) error { return l.setText(promptFile, s) }

// PlaygroundLessonProject owns a lesson program, media and an independently exportable game.
type PlaygroundLessonProject struct {
	*projectBase
	config         object
	embedded       *GameProject
	images, videos resources
}

func loadPlayground(p *projectBase) (*PlaygroundLessonProject, error) {
	cfg, err := p.doc(indexFile, "playground-lesson/index")
	if err != nil {
		return nil, err
	}
	if err = p.requireText(programFile); err != nil {
		return nil, err
	}
	root := cfg["project"].(object)["root"].(string)
	if !valid(root) || root == "assets" || strings.HasPrefix(root+"/", "assets/images/") || strings.HasPrefix(root+"/", "assets/videos/") {
		return nil, problem(p.file(indexFile), "/project/root", "invalid or overlapping path %q", root)
	}
	var embedded *GameProject
	base, gameErr := loadBase(p.tree, p.file(root+"/"))
	if gameErr == nil {
		embedded, gameErr = loadGame(base)
	}
	images, imageErr := p.resources("images", "playground-lesson/image")
	videos, videoErr := p.resources("videos", "playground-lesson/video")
	if err := errors.Join(gameErr, imageErr, videoErr); err != nil {
		return nil, err
	}
	return &PlaygroundLessonProject{projectBase: p, config: cfg, embedded: embedded, images: images, videos: videos}, nil
}

// Embedded returns the lesson's game with its own metadata and file root.
func (l *PlaygroundLessonProject) Embedded() *GameProject    { return l.embedded }
func (l *PlaygroundLessonProject) Program() string           { return l.text(programFile) }
func (l *PlaygroundLessonProject) SetProgram(s string) error { return l.setText(programFile, s) }
func (l *PlaygroundLessonProject) InEditorPath() string      { return l.config["inEditorPath"].(string) }
func (l *PlaygroundLessonProject) SetInEditorPath(s string) error {
	return setString(l.config, "inEditorPath", s)
}
func (l *PlaygroundLessonProject) CopilotContext() string { return l.config["copilotContext"].(string) }
func (l *PlaygroundLessonProject) SetCopilotContext(s string) error {
	return setString(l.config, "copilotContext", s)
}

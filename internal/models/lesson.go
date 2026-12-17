package models

import (
	"fmt"
	"strings"
	"unicode/utf8"
)

const (
	indexFile   = "index.json"
	promptFile  = "prompt.md"
	programFile = "main_course.gox"
)

func (p *Project) requireText(name string) error {
	if err := p.require(name); err != nil {
		return err
	}
	if !utf8.Valid(p.tree.files[p.file(name)]) {
		return fmt.Errorf("%s: invalid UTF-8", p.file(name))
	}
	return nil
}

// GuidedLesson combines an initial XBuilder route and verbatim Markdown.
type GuidedLesson struct {
	p      *Project
	config object
}

func (*GuidedLesson) projectContent() {}
func loadGuided(p *Project) (*GuidedLesson, error) {
	cfg, err := p.doc(indexFile, "guided-lesson/index")
	if err != nil {
		return nil, err
	}
	return &GuidedLesson{p, cfg}, p.requireText(promptFile)
}
func (l *GuidedLesson) Entrypoint() string     { return l.config["entrypoint"].(string) }
func (l *GuidedLesson) SetEntrypoint(s string) { l.config["entrypoint"] = s }
func (l *GuidedLesson) Prompt() string         { return l.p.text(promptFile) }
func (l *GuidedLesson) SetPrompt(s string)     { l.p.setText(promptFile, s) }

// PlaygroundLesson owns a lesson program, media and an independently exportable game.
type PlaygroundLesson struct {
	p              *Project
	config         object
	embedded       *Project
	images, videos map[string]object
}

func (*PlaygroundLesson) projectContent() {}
func loadPlayground(p *Project) (*PlaygroundLesson, error) {
	cfg, err := p.doc(indexFile, "playground-lesson/index")
	if err != nil {
		return nil, err
	}
	if err = p.requireText(programFile); err != nil {
		return nil, err
	}
	root := cfg["project"].(object)["root"].(string)
	if !valid(root) || root == "assets" || strings.HasPrefix(root+"/", "assets/images/") || strings.HasPrefix(root+"/", "assets/videos/") {
		return nil, fmt.Errorf("%s#/project/root: invalid or overlapping path %q", p.file(indexFile), root)
	}
	embedded, err := open(p.tree, p.file(root+"/"), true)
	if err != nil {
		return nil, err
	}
	l := &PlaygroundLesson{p: p, config: cfg, embedded: embedded}
	l.images, err = p.resources("images", "playground-lesson/image")
	if err != nil {
		return nil, err
	}
	l.videos, err = p.resources("videos", "playground-lesson/video")
	if err != nil {
		return nil, err
	}
	return l, nil
}
func (l *PlaygroundLesson) Embedded() *Project         { return l.embedded }
func (l *PlaygroundLesson) Game() *Game                { return l.embedded.content.(*Game) }
func (l *PlaygroundLesson) Program() string            { return l.p.text(programFile) }
func (l *PlaygroundLesson) SetProgram(s string)        { l.p.setText(programFile, s) }
func (l *PlaygroundLesson) InEditorPath() string       { return l.config["inEditorPath"].(string) }
func (l *PlaygroundLesson) SetInEditorPath(s string)   { l.config["inEditorPath"] = s }
func (l *PlaygroundLesson) CopilotContext() string     { return l.config["copilotContext"].(string) }
func (l *PlaygroundLesson) SetCopilotContext(s string) { l.config["copilotContext"] = s }
func (l *PlaygroundLesson) Images() []Resource         { return list(l.images) }
func (l *PlaygroundLesson) Videos() []Resource         { return list(l.videos) }

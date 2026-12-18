# Project models

Open a portable directory with `models.OpenDir`, an XBP archive with
`models.ReadXBP` (up to 512 MiB uncompressed), or a set of
project-relative paths and bytes with `models.Load`. Each project root
needs its own `builder-meta.json`. A game also needs `assets/index.json`.

## Inspect and edit

`Project.Metadata()` and `GameProject.Stage()` return detached views. Use
`RawMetadata`, `RawStage` or `Sprite.RawConfig` for extensions and the
distinction between omitted fields and explicit defaults. Changes go
through model methods.

`Project` is the shared interface for metadata and serialization. Assert
the concrete type to use operations specific to a project. For example,
`lesson.Embedded()` returns a `*models.GameProject` with its own metadata
and files. Both `Sprites()` and `Sprite(name)` access the same editable
sprites in that game.

Resource lists and lookups return handles to model data. After
`sound, err := game.Sound("pop")` succeeds, calling `sound.Rename("ding")`
updates the name, file paths and animation references. Existing handles
see the change. `ProjectPath()` is relative to the owning project.
`Bytes()` and `RawConfig()` return copies.

Use `Image.Replace(data)` or `Video.Replace(data, width, height)` to change
lesson media at its existing path. Supply both dimensions in pixels or
pass two zeros for unknown dimensions. The caller chooses bytes appropriate
for the file format. Backdrops, costumes and font families are read-only.

Scripts and text setters reject invalid UTF-8. Animation views report 25 fps
when the rate is missing or zero. The original configuration stays intact.

Sprites and sounds follow editor order, with
unlisted resources first in name order. The stage's `DrawingOrder` is
independent of that order.

```go
func moveHero(dir string, dryRun bool) (models.Changes, error) {
    d, err := models.OpenDir(dir)
    if err != nil {
        return models.Changes{}, err
    }
    game, ok := d.Project().(*models.GameProject)
    if !ok {
        return models.Changes{}, fmt.Errorf("expected a game project")
    }
    hero, err := game.Sprite("Hero")
    if err != nil {
        return models.Changes{}, err
    }
    if err := hero.MoveTo(88, 22); err != nil {
        return models.Changes{}, err
    }
    changes, err := d.Preview()
    if err != nil || dryRun {
        return changes, err
    }
    return changes, d.Save()
}
```

For lesson operations, switch on `p.(type)`. A `*models.GuidedLessonProject`
exposes its entrypoint and Markdown prompt. A `*models.PlaygroundLessonProject`
exposes its program, media and editor settings. Its `Embedded()` project
shares the lesson's file tree. Use `lesson.Embedded().Files()` for just
the game, with paths relative to its own root.

## Check a project

Use `models.CheckDir(dir)` or `models.Check(files)` for diagnostics.
Each problem includes a project-relative path, an optional JSON Pointer
and a message. Handle I/O errors separately. A valid project returns an
empty list. Invalid metadata can prevent discovery of content. Reference
checks depend on valid resource configurations. Loading and serialization
apply the same checks. These checks do not compile scripts or decode media.

## File boundaries

- `OpenDir` discovers the metadata, scripts, configurations and referenced
  assets that make up the project. Local notes, build outputs, Git metadata
  and symlinks stay out of the snapshot. Tilemap directories are opaque.
  Keep unrelated files outside `assets/tilemaps/` and the selected map's
  directory.
- `Load` and `ReadXBP` treat the supplied file set as the complete project,
  including unknown files. `Files` and `WriteXBP` preserve that boundary.
- Unchanged files keep their bytes. Edited JSON retains unknown fields.
  Sound renames update structured animation actions and leave scripts alone.
- `Preview` checks affected paths against the original snapshot.
  `Save` repeats the check before writing. Use `errors.As` with
  `*models.ConflictError` to identify the affected path. Coordinate concurrent writers separately. If a write
  fails partway through a save, reopen the directory to inspect its state.

The temporary module replacement pins the Project Spec revision from
[goplus/builder#3914](https://github.com/goplus/builder/pull/3914).
Switch to the upstream module after that PR lands.

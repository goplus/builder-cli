# Project models

Use `models.OpenDir` for a portable project directory, `models.ReadXBP` for
an archive with a caller-supplied byte limit, or `models.Load` for a snapshot
of project-relative paths and bytes. Each project root needs its own
`builder-meta.json`. A game also needs `assets/index.json`.

## Move a sprite

```go
func moveHero(dir string, dryRun bool) (models.Changes, error) {
    d, err := models.OpenDir(dir)
    if err != nil {
        return models.Changes{}, err
    }
    var game *models.Game
    switch c := d.Project().Content().(type) {
    case *models.Game:
        game = c
    case *models.PlaygroundLesson:
        game = c.Game()
    default:
        return models.Changes{}, fmt.Errorf("expected a game or playground lesson")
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

A Playground lesson and its embedded game share a file tree. Use
`lesson.Embedded().Files()` to get just the game with paths relative to
its root. Editing the game also updates the lesson snapshot. A Guided
lesson exposes its entrypoint and Markdown prompt directly.

## Editing and storage

- Metadata, stage and resource configuration getters return detached
  copies. Edit through the model methods. Sound renames update animation
  actions and leave source code unchanged.
- Loading and serialization check the embedded Project Spec schemas and
  cross-file references. They do not compile scripts or decode media.
- Unchanged files keep their original bytes. Changed JSON documents are
  re-encoded with unknown fields intact.
- Directory saves check affected paths against the original snapshot
  before writing. Coordinate concurrent writers separately. If a write
  fails partway through a save, reopen the directory to inspect its state.
- The snapshot includes unrelated regular files. Directory reads skip
  symlinks and Git metadata. Review `Project.Files()` before sharing a
  `Project.WriteXBP` archive, which includes the entire snapshot.

The temporary module replacement pins the Project Spec revision from
[goplus/builder#3914](https://github.com/goplus/builder/pull/3914).
Switch to the upstream module after that PR lands.

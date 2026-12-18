package models

import (
	"archive/zip"
	"bytes"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"maps"
	"os"
	"path"
	"path/filepath"
	"slices"
	"strings"
)

const maxXBPBytes uint64 = 512 << 20

// ReadXBP reads a ZIP snapshot without extracting entries to disk.
// The total uncompressed payload may not exceed 512 MiB.
func ReadXBP(r io.ReaderAt, size int64) (Project, error) {
	z, err := zip.NewReader(r, size)
	if err != nil {
		return nil, err
	}
	remaining := maxXBPBytes
	files := Files{}
	for _, f := range z.File {
		name := strings.TrimSuffix(f.Name, "/")
		if !valid(name) {
			return nil, fmt.Errorf("invalid archive path %q", f.Name)
		}
		if f.FileInfo().IsDir() {
			continue
		}
		if _, dup := files[name]; dup || !f.Mode().IsRegular() {
			return nil, fmt.Errorf("duplicate or irregular entry %q", name)
		}
		if f.UncompressedSize64 > remaining {
			return nil, fmt.Errorf("XBP exceeds byte limit at %s", name)
		}
		src, err := f.Open()
		if err != nil {
			return nil, err
		}
		b, err := io.ReadAll(src)
		err = errors.Join(err, src.Close())
		if err != nil {
			return nil, err
		}
		remaining -= f.UncompressedSize64
		files[name] = b
	}
	return loadSnapshot(files)
}

// WriteXBP writes a deterministic archive of the complete snapshot, including
// unknown files. Use Files to inspect the contents before sharing an archive.
func (p *projectBase) WriteXBP(w io.Writer) error {
	files, err := p.Files()
	if err != nil {
		return err
	}
	z := zip.NewWriter(w)
	for _, name := range names(files) {
		dst, err := z.Create(name)
		if err != nil {
			return err
		}
		if _, err = dst.Write(files[name]); err != nil {
			return err
		}
	}
	return z.Close()
}

// Directory tracks the original bytes for a preview and a guarded in-place save.
type Directory struct {
	project  Project
	dir      string
	original Files
}

func (d *Directory) Project() Project { return d.project }

// OpenDir reads project files on demand from the directory inventory.
// Unrelated files, Git metadata and symlinks stay outside the project.
func OpenDir(dir string) (*Directory, error) {
	abs, err := filepath.Abs(dir)
	if err != nil {
		return nil, err
	}
	root, err := os.OpenRoot(abs)
	if err != nil {
		return nil, err
	}
	defer root.Close()
	var paths []string
	err = fs.WalkDir(root.FS(), ".", func(name string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if d.Name() == ".git" {
			if d.IsDir() {
				return fs.SkipDir
			}
			return nil
		}
		if !d.Type().IsRegular() {
			return nil
		}
		paths = append(paths, name)
		return nil
	})
	if err != nil {
		return nil, err
	}
	slices.Sort(paths)
	src := &source{paths: paths, read: func(name string) ([]byte, error) {
		if _, ok := slices.BinarySearch(paths, name); !ok {
			return nil, fs.ErrNotExist
		}
		return root.ReadFile(name)
	}}
	files := Files{}
	p, err := loadSource(src, files)
	if err != nil {
		return nil, err
	}
	return &Directory{p, abs, maps.Clone(files)}, nil
}

type Changes struct{ Added, Modified, Removed []string }

func diff(before, after Files) Changes {
	var c Changes
	for _, name := range names(after) {
		if old, ok := before[name]; !ok {
			c.Added = append(c.Added, name)
		} else if !bytes.Equal(old, after[name]) {
			c.Modified = append(c.Modified, name)
		}
	}
	for _, name := range names(before) {
		if _, ok := after[name]; !ok {
			c.Removed = append(c.Removed, name)
		}
	}
	return c
}

// ConflictError identifies an affected path whose current state does not
// match the snapshot taken when the directory was opened or last saved.
type ConflictError struct {
	Path string
	Err  error
}

func (e *ConflictError) Error() string { return e.Path + ": " + e.Err.Error() }
func (e *ConflictError) Unwrap() error { return e.Err }

// Preview checks the current filesystem without writing. Save repeats the
// check, since the directory may change after a preview.
func (d *Directory) Preview() (Changes, error) { return d.apply(false) }

// Save writes changes atomically per modified file, not across files.
func (d *Directory) Save() error {
	_, err := d.apply(true)
	return err
}

func (d *Directory) apply(write bool) (Changes, error) {
	files, err := d.project.Files()
	if err != nil {
		return Changes{}, err
	}
	c := diff(d.original, files)
	root, err := os.OpenRoot(d.dir)
	if err != nil {
		return Changes{}, err
	}
	defer root.Close()
	modes := map[string]fs.FileMode{}
	if err := d.preflight(root, c, modes); err != nil {
		return Changes{}, err
	}
	if write {
		if err := writeChanges(root, c, files, modes); err != nil {
			return Changes{}, err
		}
		d.original = files
	}
	return c, nil
}

func (d *Directory) preflight(root *os.Root, c Changes, modes map[string]fs.FileMode) error {
	for _, group := range [][]string{c.Added, c.Modified, c.Removed} {
		for _, name := range group {
			if _, err := filepath.Localize(name); err != nil {
				return err
			}
			for part := name; part != "."; part = path.Dir(part) {
				if path.Base(part) == ".git" {
					return fmt.Errorf("reserved path %q", name)
				}
				info, err := root.Lstat(part)
				if errors.Is(err, fs.ErrNotExist) {
					continue
				}
				if err != nil {
					return err
				}
				if info.Mode()&fs.ModeSymlink != 0 {
					return &ConflictError{name, fmt.Errorf("symlink at %q", part)}
				}
				if part == name {
					modes[name] = info.Mode()
				}
			}
			if old, exists := d.original[name]; exists {
				if mode, ok := modes[name]; !ok || !mode.IsRegular() {
					return &ConflictError{name, errors.New("missing or replaced")}
				}
				current, err := root.ReadFile(name)
				if err != nil {
					return err
				}
				if !bytes.Equal(old, current) {
					return &ConflictError{name, errors.New("modified outside the project model")}
				}
			} else if _, ok := modes[name]; ok {
				return &ConflictError{name, fs.ErrExist}
			}
		}
	}
	return nil
}

func writeChanges(root *os.Root, c Changes, files Files, modes map[string]fs.FileMode) error {
	for _, name := range c.Added {
		if err := root.MkdirAll(path.Dir(name), 0755); err != nil {
			return err
		}
		if err := writeNew(root, name, files[name], 0644); err != nil {
			return err
		}
	}
	for _, name := range c.Modified {
		if err := replace(root, name, files[name], modes[name].Perm()); err != nil {
			return err
		}
	}
	for _, name := range c.Removed {
		if err := root.Remove(name); err != nil {
			return err
		}
	}
	return nil
}
func writeNew(root *os.Root, name string, data []byte, mode fs.FileMode) error {
	f, err := root.OpenFile(name, os.O_CREATE|os.O_EXCL|os.O_WRONLY, mode)
	if err != nil {
		return err
	}
	_, err = f.Write(data)
	err = errors.Join(err, f.Close())
	if err != nil {
		root.Remove(name)
	}
	return err
}
func replace(root *os.Root, name string, data []byte, mode fs.FileMode) error {
	tmp := name + ".xb-tmp"
	if err := writeNew(root, tmp, data, mode); err != nil {
		return err
	}
	if err := root.Rename(tmp, name); err != nil {
		root.Remove(tmp)
		return err
	}
	return nil
}

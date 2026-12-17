package models

import (
	"archive/zip"
	"bytes"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path"
	"path/filepath"
	"strings"
)

// ReadXBP reads a ZIP snapshot without extracting entries to disk.
// maxBytes bounds the total uncompressed payload.
func ReadXBP(r io.ReaderAt, size, maxBytes int64) (*Project, error) {
	z, err := zip.NewReader(r, size)
	if err != nil {
		return nil, err
	}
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
		if maxBytes < 0 || f.UncompressedSize64 > uint64(maxBytes) {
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
		maxBytes -= int64(len(b))
		files[name] = b
	}
	return Load(files)
}

// WriteXBP writes a deterministic archive of the complete snapshot, including
// unknown files. Use Files to inspect the contents before sharing an archive.
func (p *Project) WriteXBP(w io.Writer) error {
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
	project  *Project
	dir      string
	original Files
}

func (d *Directory) Project() *Project { return d.project }

// OpenDir reads a local project, excluding version control data and symlinks.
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
	files := Files{}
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
		data, err := root.ReadFile(name)
		if err != nil {
			return err
		}
		files[name] = data
		return nil
	})
	if err != nil {
		return nil, err
	}
	p, err := Load(files)
	if err != nil {
		return nil, err
	}
	return &Directory{p, abs, files}, nil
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
func (d *Directory) Preview() (Changes, error) {
	files, err := d.project.Files()
	if err != nil {
		return Changes{}, err
	}
	return diff(d.original, files), nil
}

// Save preflights every affected file. Writes are atomic per modified file,
// not across a set of files. Concurrent editing needs external coordination.
func (d *Directory) Save() error {
	files, err := d.project.Files()
	if err != nil {
		return err
	}
	c := diff(d.original, files)
	root, err := os.OpenRoot(d.dir)
	if err != nil {
		return err
	}
	defer root.Close()
	modes := map[string]fs.FileMode{}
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
					return fmt.Errorf("symlink at %q", part)
				}
				if part == name {
					modes[name] = info.Mode()
				}
			}
			if old, exists := d.original[name]; exists {
				if mode, ok := modes[name]; !ok || !mode.IsRegular() {
					return fmt.Errorf("%s: missing or replaced", name)
				}
				current, err := root.ReadFile(name)
				if err != nil {
					return err
				}
				if !bytes.Equal(old, current) {
					return fmt.Errorf("%s: modified outside the project model", name)
				}
			} else if _, ok := modes[name]; ok {
				return fmt.Errorf("%s: %w", name, fs.ErrExist)
			}
		}
	}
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
	d.original = files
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

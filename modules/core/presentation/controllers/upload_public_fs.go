package controllers

import (
	"errors"
	"io/fs"
	"net/http"
	"os"
	"path"
	"path/filepath"
	"strings"

	"github.com/iota-uz/iota-sdk/pkg/config/stdconfig/uploadsconfig"
)

// publicUploadsFS serves the uploads root without ever serving the private
// directory, on any filesystem. A path is refused when one of its segments
// names the private directory the way a case-insensitive filesystem or
// Windows may resolve it, and an opened file is refused when it, or a
// directory it lies in once symlinks are resolved, is the private directory.
type publicUploadsFS struct {
	root  string
	files http.FileSystem
}

func newPublicUploadsFS(root string) http.FileSystem {
	return &publicUploadsFS{root: root, files: http.Dir(root)}
}

func (p *publicUploadsFS) Open(name string) (http.File, error) {
	if namesPrivateDirectory(name) {
		return nil, os.ErrNotExist
	}
	file, err := p.files.Open(name)
	if err != nil {
		return nil, err
	}
	opened, err := file.Stat()
	if err != nil {
		_ = file.Close()
		return nil, err
	}
	if p.insidePrivateDirectory(filepath.Join(p.root, filepath.FromSlash(path.Clean("/"+name))), opened) {
		_ = file.Close()
		return nil, os.ErrNotExist
	}
	return file, nil
}

// insidePrivateDirectory compares by file identity, so it holds whatever the
// spelling: case, Unicode folding, Windows short names or symlinks. A file
// whose resolved path cannot be read is treated as private.
func (p *publicUploadsFS) insidePrivateDirectory(full string, opened os.FileInfo) bool {
	private, err := os.Stat(filepath.Join(p.root, uploadsconfig.PrivateDirectory))
	if err != nil {
		// Without a private directory nothing is private; any other error
		// cannot rule it out.
		return !errors.Is(err, fs.ErrNotExist)
	}
	resolved, err := filepath.EvalSymlinks(full)
	if err != nil {
		return true
	}
	if info, err := os.Stat(resolved); err != nil || !os.SameFile(info, opened) {
		return true
	}
	for dir := resolved; ; {
		info, err := os.Stat(dir)
		if err != nil {
			return true
		}
		if os.SameFile(info, private) {
			return true
		}
		parent := filepath.Dir(dir)
		if parent == dir {
			return false
		}
		dir = parent
	}
}

// namesPrivateDirectory reports a path with a segment that a filesystem may
// resolve to the private directory: compared case-insensitively, with
// trailing dots and spaces trimmed and an NTFS stream suffix (":...")
// dropped, as Windows resolves them.
func namesPrivateDirectory(name string) bool {
	for _, segment := range strings.FieldsFunc(filepath.ToSlash(name), func(r rune) bool { return r == '/' || r == '\\' }) {
		if i := strings.IndexByte(segment, ':'); i >= 0 {
			segment = segment[:i]
		}
		segment = strings.TrimRight(segment, ". ")
		if strings.EqualFold(segment, uploadsconfig.PrivateDirectory) {
			return true
		}
	}
	return false
}

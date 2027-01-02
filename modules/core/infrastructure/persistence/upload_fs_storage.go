// Package persistence provides this package.
package persistence

import (
	"context"
	"errors"
	"io"
	"io/fs"
	"mime"
	"os"
	"path/filepath"
	"strings"

	"github.com/iota-uz/iota-sdk/modules/core/domain/entities/upload"
	"github.com/iota-uz/iota-sdk/pkg/config/stdconfig/uploadsconfig"
	"github.com/iota-uz/iota-sdk/pkg/serrors"
)

// ErrPathOutsideUploadsRoot is returned for a write, rename or delete of a
// path that resolves outside the uploads root.
var ErrPathOutsideUploadsRoot = errors.New("path outside the uploads root")

// FSStorage keeps uploads on the local filesystem under the uploads root.
// Stored paths are relative to the working directory or absolute. Writes,
// renames and deletes of a path outside the root are refused, lexically and
// after resolving symlinks: a symlinked directory below the root that points
// outside it does not let a write through, and Save does not write through a
// symlink in the final component. Reads are not checked, so records stored
// under an earlier uploads root stay readable.
type FSStorage struct {
	root string
	// resolvedRoot is root with symlinks resolved.
	resolvedRoot string
}

func NewFSStorage(cfg *uploadsconfig.Config) (*FSStorage, error) {
	const op serrors.Op = "persistence.NewFSStorage"
	uploadsPath := "static"
	if cfg != nil && cfg.Path != "" {
		uploadsPath = cfg.Path
	}
	workDir, err := os.Getwd()
	if err != nil {
		return nil, serrors.Wrap(op, err)
	}
	fullPath := uploadsPath
	if !filepath.IsAbs(fullPath) {
		fullPath = filepath.Join(workDir, fullPath)
	}
	if err := os.MkdirAll(fullPath, 0755); err != nil {
		return nil, serrors.Wrap(op, err)
	}
	if err := os.Chmod(fullPath, 0755); err != nil {
		return nil, serrors.Wrap(op, err)
	}
	privatePath := filepath.Join(fullPath, uploadsconfig.PrivateDirectory)
	if err := os.MkdirAll(privatePath, 0700); err != nil {
		return nil, serrors.Wrap(op, err)
	}
	if err := os.Chmod(privatePath, 0700); err != nil {
		return nil, serrors.Wrap(op, err)
	}
	root := filepath.Clean(fullPath)
	resolvedRoot, err := filepath.EvalSymlinks(root)
	if err != nil {
		return nil, serrors.Wrap(op, err)
	}
	return &FSStorage{root: root, resolvedRoot: resolvedRoot}, nil
}

// within refuses a path that is not below the uploads root, lexically or once
// the symlinks of its deepest existing ancestor directory are resolved. The
// final component is not resolved: Rename and Delete act on a link itself,
// and Save refuses one.
func (s *FSStorage) within(fileName string) error {
	if s.root == "" {
		return nil
	}
	outside := &fs.PathError{Op: "write", Path: fileName, Err: ErrPathOutsideUploadsRoot}
	abs, err := filepath.Abs(fileName)
	if err != nil {
		return err
	}
	if !below(s.root, abs) {
		return outside
	}
	ancestor := filepath.Dir(abs)
	for {
		if _, err := os.Lstat(ancestor); err == nil {
			break
		} else if !errors.Is(err, fs.ErrNotExist) {
			return err
		}
		ancestor = filepath.Dir(ancestor)
	}
	resolved, err := filepath.EvalSymlinks(ancestor)
	if err != nil {
		return err
	}
	if resolved != s.resolvedRoot && !below(s.resolvedRoot, resolved) {
		return outside
	}
	return nil
}

// below reports whether path is strictly inside dir; both are absolute and
// clean.
func below(dir, path string) bool {
	rel, err := filepath.Rel(dir, path)
	return err == nil && rel != "." && rel != ".." && !strings.HasPrefix(rel, ".."+string(filepath.Separator)) && !filepath.IsAbs(rel)
}

func (s *FSStorage) Open(ctx context.Context, fileName string) ([]byte, error) {
	bytes, err := os.ReadFile(fileName)
	if err != nil {
		return nil, err
	}
	return bytes, nil
}

func (s *FSStorage) Save(ctx context.Context, fileName string, bytes []byte) error {
	if err := s.within(fileName); err != nil {
		return err
	}
	if info, err := os.Lstat(fileName); err == nil && info.Mode()&fs.ModeSymlink != 0 {
		return &fs.PathError{Op: "write", Path: fileName, Err: ErrPathOutsideUploadsRoot}
	}
	// openNoFollow refuses a final symlink created after the check, where
	// the platform supports it.
	file, err := os.OpenFile(fileName, os.O_WRONLY|os.O_CREATE|os.O_TRUNC|openNoFollow, 0644)
	if err != nil {
		return err
	}
	if _, err := file.Write(bytes); err != nil {
		_ = file.Close()
		return err
	}
	return file.Close()
}

func (s *FSStorage) SaveReader(ctx context.Context, fileName string, r io.Reader, _ int64, _ string) error {
	if err := s.within(fileName); err != nil {
		return err
	}
	if info, err := os.Lstat(fileName); err == nil && info.Mode()&fs.ModeSymlink != 0 {
		return &fs.PathError{Op: "write", Path: fileName, Err: ErrPathOutsideUploadsRoot}
	}
	file, err := os.OpenFile(fileName, os.O_WRONLY|os.O_CREATE|os.O_TRUNC|openNoFollow, 0644)
	if err != nil {
		return err
	}
	if _, err := io.Copy(file, r); err != nil {
		_ = file.Close()
		_ = os.Remove(fileName)
		return err
	}
	return file.Close()
}

func (s *FSStorage) Rename(ctx context.Context, oldPath, newPath string) error {
	if err := s.within(oldPath); err != nil {
		return err
	}
	if err := s.within(newPath); err != nil {
		return err
	}
	return os.Rename(oldPath, newPath)
}

// Copy implements upload.CopyingStorage. Two spellings of one file are left
// alone: writing the target would empty the source first.
func (s *FSStorage) Copy(ctx context.Context, sourcePath, targetPath string) error {
	source, err := os.Stat(sourcePath)
	if err != nil {
		return err
	}
	if target, err := os.Stat(targetPath); err == nil && os.SameFile(source, target) {
		return nil
	}
	return streamUpload(ctx, s, sourcePath, s, targetPath)
}

func (s *FSStorage) OpenReader(ctx context.Context, fileName string) (io.ReadCloser, upload.ObjectInfo, error) {
	file, err := os.Open(fileName)
	if err != nil {
		return nil, upload.ObjectInfo{}, err
	}
	stat, err := file.Stat()
	if err != nil {
		_ = file.Close()
		return nil, upload.ObjectInfo{}, err
	}
	if stat.IsDir() {
		_ = file.Close()
		return nil, upload.ObjectInfo{}, &fs.PathError{Op: "open", Path: fileName, Err: fs.ErrNotExist}
	}
	return file, upload.ObjectInfo{
		Size:        stat.Size(),
		ContentType: mime.TypeByExtension(filepath.Ext(fileName)),
		ModTime:     stat.ModTime(),
	}, nil
}

func (s *FSStorage) Delete(ctx context.Context, fileName string) error {
	if err := s.within(fileName); err != nil {
		return err
	}
	if err := os.Remove(fileName); err != nil && !errors.Is(err, fs.ErrNotExist) {
		return err
	}
	return nil
}

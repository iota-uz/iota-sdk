package persistence_test

import (
	"context"
	"io/fs"
	"os"
	"path/filepath"
	"testing"

	"github.com/iota-uz/iota-sdk/modules/core/infrastructure/persistence"
	"github.com/iota-uz/iota-sdk/pkg/config/stdconfig/uploadsconfig"
	"github.com/stretchr/testify/require"
)

// A symlink below the root that points outside it must not carry a write,
// rename or delete out of the root.
func TestFSStorage_RefusesSymlinksThatLeaveTheRoot(t *testing.T) {
	t.Parallel()
	base := t.TempDir()
	root := filepath.Join(base, "uploads")
	outsideDir := filepath.Join(base, "outside")
	require.NoError(t, os.MkdirAll(outsideDir, 0o755))
	storage, err := persistence.NewFSStorage(&uploadsconfig.Config{Path: root})
	require.NoError(t, err)
	ctx := context.Background()

	require.NoError(t, os.Symlink(outsideDir, filepath.Join(root, "link")))
	victim := filepath.Join(outsideDir, "victim.txt")
	require.NoError(t, os.WriteFile(victim, []byte("keep"), 0o600))
	require.NoError(t, os.Symlink(victim, filepath.Join(root, "file-link.txt")))
	inside := filepath.Join(root, "a.txt")
	require.NoError(t, storage.Save(ctx, inside, []byte("a")))

	throughDir := filepath.Join(root, "link", "victim.txt")
	require.ErrorIs(t, storage.Save(ctx, throughDir, []byte("x")), persistence.ErrPathOutsideUploadsRoot)
	require.ErrorIs(t, storage.Save(ctx, filepath.Join(root, "link", "new.html"), []byte("x")), persistence.ErrPathOutsideUploadsRoot)
	require.ErrorIs(t, storage.Save(ctx, filepath.Join(root, "link", "missing", "new.html"), []byte("x")), persistence.ErrPathOutsideUploadsRoot)
	require.ErrorIs(t, storage.Save(ctx, filepath.Join(root, "file-link.txt"), []byte("x")), persistence.ErrPathOutsideUploadsRoot)
	require.ErrorIs(t, storage.Rename(ctx, inside, filepath.Join(root, "link", "moved.txt")), persistence.ErrPathOutsideUploadsRoot)
	require.ErrorIs(t, storage.Rename(ctx, throughDir, filepath.Join(root, "moved.txt")), persistence.ErrPathOutsideUploadsRoot)
	require.ErrorIs(t, storage.Delete(ctx, throughDir), persistence.ErrPathOutsideUploadsRoot)

	data, err := os.ReadFile(victim)
	require.NoError(t, err)
	require.Equal(t, "keep", string(data))
	for _, name := range []string{"new.html", "moved.txt"} {
		_, err = os.Stat(filepath.Join(outsideDir, name))
		require.ErrorIs(t, err, fs.ErrNotExist, name)
	}
	_, err = os.Stat(inside)
	require.NoError(t, err, "a refused rename leaves the source in place")

	// Deleting the file symlink removes the link, not its target.
	require.NoError(t, storage.Delete(ctx, filepath.Join(root, "file-link.txt")))
	data, err = os.ReadFile(victim)
	require.NoError(t, err)
	require.Equal(t, "keep", string(data))

	// A symlinked directory that stays inside the root is usable, and a
	// record stored outside the root stays readable.
	require.NoError(t, os.MkdirAll(filepath.Join(root, "archive"), 0o755))
	require.NoError(t, os.Symlink(filepath.Join(root, "archive"), filepath.Join(root, "current")))
	require.NoError(t, storage.Save(ctx, filepath.Join(root, "current", "b.txt"), []byte("b")))
	require.NoError(t, storage.Rename(ctx, filepath.Join(root, "current", "b.txt"), filepath.Join(root, "b.txt")))
	require.NoError(t, storage.Delete(ctx, filepath.Join(root, "b.txt")))
	read, err := storage.Open(ctx, victim)
	require.NoError(t, err)
	require.Equal(t, "keep", string(read))
}

// The uploads root may itself be reached through a symlink, as a temporary
// directory often is.
func TestFSStorage_RootBehindASymlink(t *testing.T) {
	t.Parallel()
	base := t.TempDir()
	target := filepath.Join(base, "target")
	require.NoError(t, os.MkdirAll(target, 0o755))
	alias := filepath.Join(base, "alias")
	require.NoError(t, os.Symlink(target, alias))
	storage, err := persistence.NewFSStorage(&uploadsconfig.Config{Path: alias})
	require.NoError(t, err)
	ctx := context.Background()
	require.NoError(t, storage.Save(ctx, filepath.Join(alias, "a.txt"), []byte("a")))
	require.NoError(t, storage.Rename(ctx, filepath.Join(alias, "a.txt"), filepath.Join(alias, "b.txt")))
	require.NoError(t, storage.Delete(ctx, filepath.Join(alias, "b.txt")))
}

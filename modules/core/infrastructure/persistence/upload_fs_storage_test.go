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

// Falsely green if the private directory starts with mode 0700.
func TestNewFSStorage_RestrictsExistingPrivateDirectory(t *testing.T) {
	t.Parallel()
	root := t.TempDir()
	privatePath := filepath.Join(root, uploadsconfig.PrivateDirectory)
	require.NoError(t, os.MkdirAll(privatePath, 0755))
	require.NoError(t, os.Chmod(privatePath, 0755))

	_, err := persistence.NewFSStorage(&uploadsconfig.Config{Path: root})
	require.NoError(t, err)

	rootInfo, err := os.Stat(root)
	require.NoError(t, err)
	require.Equal(t, os.FileMode(0755), rootInfo.Mode().Perm())
	info, err := os.Stat(privatePath)
	require.NoError(t, err)
	require.Equal(t, os.FileMode(0700), info.Mode().Perm())
}

func TestFSStorage_RefusesWritesOutsideItsRoot(t *testing.T) {
	t.Parallel()
	base := t.TempDir()
	root := filepath.Join(base, "uploads")
	storage, err := persistence.NewFSStorage(&uploadsconfig.Config{Path: root})
	require.NoError(t, err)
	ctx := context.Background()
	inside := filepath.Join(root, "a.txt")
	require.NoError(t, storage.Save(ctx, inside, []byte("a")))
	require.NoError(t, storage.Save(ctx, filepath.Join(root, uploadsconfig.PrivateDirectory, "p.txt"), []byte("p")))

	outside := []string{
		filepath.Join(base, "evil.html"),
		filepath.Join(root, "..", "evil.html"),
		filepath.Join(root, "x", "..", "..", "evil.html"),
		root,
		filepath.Join(base, "uploads-sibling", "evil.html"),
	}
	for _, target := range outside {
		require.ErrorIs(t, storage.Save(ctx, target, []byte("x")), persistence.ErrPathOutsideUploadsRoot, target)
		require.ErrorIs(t, storage.Rename(ctx, inside, target), persistence.ErrPathOutsideUploadsRoot, target)
		require.ErrorIs(t, storage.Delete(ctx, target), persistence.ErrPathOutsideUploadsRoot, target)
	}
	victim := filepath.Join(base, "victim.txt")
	require.NoError(t, os.WriteFile(victim, []byte("keep"), 0o600))
	require.ErrorIs(t, storage.Rename(ctx, victim, filepath.Join(root, "moved.txt")), persistence.ErrPathOutsideUploadsRoot)
	require.ErrorIs(t, storage.Delete(ctx, victim), persistence.ErrPathOutsideUploadsRoot)
	_, err = os.Stat(filepath.Join(base, "evil.html"))
	require.ErrorIs(t, err, fs.ErrNotExist)
	data, err := os.ReadFile(victim)
	require.NoError(t, err)
	require.Equal(t, "keep", string(data))
}

func TestFSStorage_RelativeRootFollowsTheWorkingDirectory(t *testing.T) {
	t.Chdir(t.TempDir())
	storage, err := persistence.NewFSStorage(&uploadsconfig.Config{Path: "static"})
	require.NoError(t, err)
	require.NoError(t, storage.Save(context.Background(), "static/ok.txt", []byte("x")))
	require.ErrorIs(t, storage.Save(context.Background(), "../.env", []byte("x")), persistence.ErrPathOutsideUploadsRoot)
	require.ErrorIs(t, storage.Save(context.Background(), "static/../../tmp/evil.html", []byte("x")), persistence.ErrPathOutsideUploadsRoot)
}

func TestFSStorage_Copy(t *testing.T) {
	t.Chdir(t.TempDir())
	storage, err := persistence.NewFSStorage(&uploadsconfig.Config{Path: "static"})
	require.NoError(t, err)
	source := filepath.Join("static", "a.txt")
	require.NoError(t, storage.Save(t.Context(), source, []byte("content")))
	absolute, err := filepath.Abs(source)
	require.NoError(t, err)

	for _, target := range []string{source, absolute, filepath.Join("static", "b.txt")} {
		require.NoError(t, persistence.CopyUpload(t.Context(), storage, source, target))
		for _, path := range []string{source, target} {
			content, err := storage.Open(t.Context(), path)
			require.NoError(t, err)
			require.Equal(t, "content", string(content), path)
		}
	}
	require.ErrorIs(t, persistence.CopyUpload(t.Context(), storage, source, "outside.txt"), persistence.ErrPathOutsideUploadsRoot)
}

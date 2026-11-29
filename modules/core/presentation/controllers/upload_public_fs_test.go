package controllers

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/iota-uz/iota-sdk/pkg/config/stdconfig/uploadsconfig"
)

func TestNamesPrivateDirectory(t *testing.T) {
	t.Parallel()
	for _, name := range []string{
		"/.private", "/.private/x.png", ".private/x.png", "/a/.private/b",
		"/.PRIVATE/x.png", "/.Private/x", "/.private./x", "/.private. ./x", "/.private /x",
		"/.private::$INDEX_ALLOCATION/x", "/.private:stream/x", `\.private\x.png`, "/a\\.PRIVATE.\\x",
	} {
		assert.True(t, namesPrivateDirectory(name), name)
	}
	for _, name := range []string{
		"/", "/x.png", "/private/x", "/.privatex/x", "/x.private/y", "/a.private", "/.priv/x", "/..private/x", "/.private-dir/x",
	} {
		assert.False(t, namesPrivateDirectory(name), name)
	}
}

func TestPublicUploadsFS_RefusesThePrivateDirectoryByIdentity(t *testing.T) {
	t.Parallel()
	root := t.TempDir()
	private := filepath.Join(root, uploadsconfig.PrivateDirectory)
	require.NoError(t, os.MkdirAll(private, 0o700))
	require.NoError(t, os.WriteFile(filepath.Join(private, "secret.png"), []byte("s"), 0o600))
	require.NoError(t, os.WriteFile(filepath.Join(root, "public.png"), []byte("p"), 0o600))
	if err := os.Symlink(private, filepath.Join(root, "alias")); err != nil {
		t.Skipf("symlinks unavailable: %v", err)
	}
	fs := newPublicUploadsFS(root)

	_, err := fs.Open("/alias/secret.png")
	require.ErrorIs(t, err, os.ErrNotExist, "a symlinked directory is checked by identity, not by name")

	file, err := fs.Open("/public.png")
	require.NoError(t, err)
	require.NoError(t, file.Close())

	// Without the name check, identity alone still refuses a case variant
	// where the filesystem folds case.
	upper := filepath.Join(root, ".PRIVATE", "secret.png")
	info, err := os.Stat(upper)
	if err != nil {
		t.Skip("the temporary directory is on a case-sensitive filesystem")
	}
	assert.True(t, fs.(*publicUploadsFS).insidePrivateDirectory(upper, info))
	public, err := os.Stat(filepath.Join(root, "PUBLIC.PNG"))
	require.NoError(t, err)
	assert.False(t, fs.(*publicUploadsFS).insidePrivateDirectory(filepath.Join(root, "PUBLIC.PNG"), public))
}

// A private directory that cannot be read cannot be ruled out, so the file is
// treated as private; only a missing one makes nothing private.
func TestPublicUploadsFS_UnreadablePrivateDirectoryDenies(t *testing.T) {
	t.Parallel()
	root := t.TempDir()
	require.NoError(t, os.WriteFile(filepath.Join(root, "public.png"), []byte("p"), 0o600))
	public, err := os.Stat(filepath.Join(root, "public.png"))
	require.NoError(t, err)
	fs := newPublicUploadsFS(root).(*publicUploadsFS)
	assert.False(t, fs.insidePrivateDirectory(filepath.Join(root, "public.png"), public), "no private directory")

	// A self-referencing symlink makes the stat fail with ELOOP.
	if err := os.Symlink(uploadsconfig.PrivateDirectory, filepath.Join(root, uploadsconfig.PrivateDirectory)); err != nil {
		t.Skipf("symlinks unavailable: %v", err)
	}
	_, err = os.Stat(filepath.Join(root, uploadsconfig.PrivateDirectory))
	require.Error(t, err)
	require.NotErrorIs(t, err, os.ErrNotExist)
	assert.True(t, fs.insidePrivateDirectory(filepath.Join(root, "public.png"), public))
}

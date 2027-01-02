package sdk

import (
	"archive/zip"
	"context"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/stretchr/testify/require"
)

// writeProxyModule adds a module version to a GOPROXY directory.
func writeProxyModule(t *testing.T, proxy, path, version string, files map[string]string) {
	t.Helper()
	dir := filepath.Join(proxy, filepath.FromSlash(path), "@v")
	require.NoError(t, os.MkdirAll(dir, 0755))
	require.NoError(t, os.WriteFile(filepath.Join(dir, version+".info"), []byte(fmt.Sprintf(`{"Version":%q}`, version)), 0600))
	require.NoError(t, os.WriteFile(filepath.Join(dir, version+".mod"), []byte(files["go.mod"]), 0600))
	archive, err := os.Create(filepath.Join(dir, version+".zip"))
	require.NoError(t, err)
	w := zip.NewWriter(archive)
	for name, body := range files {
		f, err := w.Create(path + "@" + version + "/" + name)
		require.NoError(t, err)
		_, err = f.Write([]byte(body))
		require.NoError(t, err)
	}
	require.NoError(t, w.Close())
	require.NoError(t, archive.Close())
}

// False green: a fake Go command would report success without resolving the
// dependencies the release added.
func TestFinalize_MovesCompanionModulesAndCompletesGoSum(t *testing.T) {
	const companion = GoModulePath + "/mcpgateway"
	proxy := t.TempDir()
	t.Setenv("GOENV", "off")
	t.Setenv("GOPROXY", "file://"+filepath.ToSlash(proxy))
	t.Setenv("GOSUMDB", "off")
	t.Setenv("GONOSUMDB", "")
	t.Setenv("GOPRIVATE", "")
	t.Setenv("GONOPROXY", "")
	t.Setenv("GOFLAGS", "-modcacherw")
	t.Setenv("GOMODCACHE", t.TempDir())

	const goLine = "\n\ngo 1.24\n"
	writeProxyModule(t, proxy, "example.com/added", "v1.0.0", map[string]string{
		"go.mod": "module example.com/added" + goLine, "added.go": "package added\n\nconst Name = 1\n",
	})
	for _, version := range []string{"v0.5.0", "v0.6.0"} {
		mod, body := "module "+GoModulePath+goLine, "package sdk\n\nconst Name = 1\n"
		if version == "v0.6.0" {
			mod += "\nrequire example.com/added v1.0.0\n"
			body = "package sdk\n\nimport \"example.com/added\"\n\nconst Name = added.Name\n"
		}
		writeProxyModule(t, proxy, GoModulePath, version, map[string]string{"go.mod": mod, "sdk.go": body})
		writeProxyModule(t, proxy, companion, version, map[string]string{
			"go.mod": "module " + companion + goLine, "gateway.go": "package mcpgateway\n\nconst Name = 1\n",
		})
	}

	root := t.TempDir()
	goMod := "module consumer.test/app" + goLine + "\nrequire (\n\t" + GoModulePath + " v0.5.0\n\t" + companion + " v0.5.0\n)\n"
	require.NoError(t, os.WriteFile(filepath.Join(root, "go.mod"), []byte(goMod), 0600))
	require.NoError(t, os.WriteFile(filepath.Join(root, "main.go"), []byte(
		"package main\n\nimport (\n\tsdk \""+GoModulePath+"\"\n\t\""+companion+"\"\n)\n\nfunc main() { println(sdk.Name, mcpgateway.Name) }\n"), 0600))
	require.NoError(t, WriteDependency(root, Dependency{PR: 12, Channel: "preview", GoDir: "."}))
	_, err := (ExecRunner{}).Run(t.Context(), root, nil, "env", "GOWORK=off", "go", "mod", "tidy")
	require.NoError(t, err)

	sha := strings.Repeat("a", 40)
	runner := fakeRunner{call: func(dir string, input []byte, name string, args []string) ([]byte, error) {
		if name == "env" {
			return (ExecRunner{}).Run(context.Background(), dir, input, name, args...)
		}
		if name == "git" {
			return nil, nil
		}
		switch endpoint := args[3]; {
		case strings.Contains(endpoint, "pulls/"):
			return encoded(Pull{Merged: true, Merge: sha}), nil
		case strings.Contains(endpoint, "contents/state.json"):
			return fileResponse(State{Ready: &Candidate{Version: "0.6.0", SHA: sha, Phase: "ready"}}, "state"), nil
		case strings.Contains(endpoint, "compare/"):
			return []byte(`{"status":"identical"}`), nil
		case strings.Contains(endpoint, "commits/"):
			return encoded(map[string]string{"sha": sha}), nil
		}
		return nil, fmt.Errorf("unexpected call %s %v", name, args)
	}}
	changed, err := (GitHub{Runner: runner, Repo: Repository}).Finalize(t.Context(), root)
	require.NoError(t, err)
	require.True(t, changed)

	mod, err := os.ReadFile(filepath.Join(root, "go.mod"))
	require.NoError(t, err)
	require.Contains(t, string(mod), GoModulePath+" v0.6.0")
	require.Contains(t, string(mod), companion+" v0.6.0")
	sum, err := os.ReadFile(filepath.Join(root, "go.sum"))
	require.NoError(t, err)
	require.Contains(t, string(sum), "example.com/added v1.0.0 h1:")
	require.NotContains(t, string(sum), "v0.5.0")
}

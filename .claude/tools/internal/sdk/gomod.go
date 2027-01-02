package sdk

import (
	"context"
	"encoding/json"
	"fmt"
	"strings"
)

// updateGoModules moves the SDK and its companion modules the consumer requires
// (such as mcpgateway) to version, and completes go.mod and go.sum.
func updateGoModules(ctx context.Context, runner Runner, goDir, version string) error {
	required, err := companionModules(ctx, runner, goDir)
	if err != nil {
		return err
	}
	get := []string{"GOWORK=off", "go", "get", GoModulePath + "@" + version}
	for path := range required {
		get = append(get, path+"@"+version)
	}
	if _, err = runner.Run(ctx, goDir, nil, "env", get...); err != nil {
		return err
	}
	if _, err = runner.Run(ctx, goDir, nil, "env", "GOWORK=off", "go", "mod", "tidy"); err != nil {
		return err
	}
	if required, err = companionModules(ctx, runner, goDir); err != nil {
		return err
	}
	for path, got := range required {
		if got != version {
			return fmt.Errorf("%s is at %s after the update, want %s", path, got, version)
		}
	}
	return nil
}

// companionModules returns the versions of the modules under GoModulePath, other
// than the SDK itself, that go.mod requires.
func companionModules(ctx context.Context, runner Runner, goDir string) (map[string]string, error) {
	out, err := runner.Run(ctx, goDir, nil, "env", "GOWORK=off", "go", "mod", "edit", "-json")
	if err != nil {
		return nil, err
	}
	var mod struct {
		Require []struct{ Path, Version string }
	}
	if err = json.Unmarshal(out, &mod); err != nil {
		return nil, fmt.Errorf("read go.mod: %w", err)
	}
	modules := make(map[string]string)
	for _, r := range mod.Require {
		if strings.HasPrefix(r.Path, GoModulePath+"/") {
			modules[r.Path] = r.Version
		}
	}
	return modules, nil
}

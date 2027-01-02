package config_test

import (
	"errors"
	"testing"

	"github.com/iota-uz/iota-sdk/pkg/config"
	"github.com/iota-uz/iota-sdk/pkg/config/providers/static"
)

var errMissingShared = errors.New("shared.name is missing")

type crossPrefixCfg struct {
	Own    string `koanf:"own"`
	Shared string `koanf:"-"`
}

func (crossPrefixCfg) ConfigPrefix() string { return "cross" }

func (c *crossPrefixCfg) LoadSource(src config.Source) error {
	value, ok := src.Get("shared.name")
	if !ok {
		return errMissingShared
	}
	c.Shared, _ = value.(string)
	return nil
}

func TestRegister_SourceLoader(t *testing.T) {
	t.Parallel()

	src, err := config.Build(static.New(map[string]any{"cross.own": "a", "shared.name": "b"}))
	if err != nil {
		t.Fatalf("Build: %v", err)
	}
	cfg, err := config.Register[crossPrefixCfg](config.NewRegistry(src))
	if err != nil {
		t.Fatalf("Register: %v", err)
	}
	if cfg.Own != "a" || cfg.Shared != "b" {
		t.Errorf("got %+v, want own a and shared b", *cfg)
	}

	empty, err := config.Build(static.New(nil))
	if err != nil {
		t.Fatalf("Build: %v", err)
	}
	if _, err := config.Register[crossPrefixCfg](config.NewRegistry(empty)); !errors.Is(err, errMissingShared) {
		t.Errorf("got %v, want the LoadSource error", err)
	}
}

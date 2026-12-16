package main

import (
	"context"
	"flag"
	"fmt"
	"os"
	"os/signal"
	"syscall"

	"github.com/iota-uz/iota-sdk/internal/solidgen"
	"github.com/iota-uz/iota-sdk/pkg/entitlements"
)

func main() {
	module := flag.String("module", ".", "Go module root to scan")
	catalog := flag.String("catalog", "web/src/solid-features.generated.ts", "generated TypeScript catalog, relative to module root")
	profilePath := flag.String("profile", "", "build profile JSON read at startup, used to prune the generated catalog")
	check := flag.Bool("check", false, "verify generated files without writing")
	watch := flag.Bool("watch", false, "watch Go/TSX graph changes and reconcile generated files")
	flag.Parse()
	config := solidgen.Config{ModuleRoot: *module, Catalog: *catalog, Check: *check}
	if *profilePath != "" {
		profile, err := readProfile(*profilePath)
		if err != nil {
			_, _ = fmt.Fprintln(os.Stderr, err)
			os.Exit(1)
		}
		config.Profile = profile
	}
	if *watch {
		if *check {
			_, _ = fmt.Fprintln(os.Stderr, "-watch and -check cannot be used together")
			os.Exit(2)
		}
		ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
		defer stop()
		err := solidgen.Watch(ctx, config, func(result solidgen.Result, err error) {
			if err != nil {
				_, _ = fmt.Fprintln(os.Stderr, err)
				return
			}
			_, _ = fmt.Fprintf(os.Stdout, "Solid features: %d; generated files: %d\n", result.Features, len(result.Files))
		})
		if err != nil {
			_, _ = fmt.Fprintln(os.Stderr, err)
			os.Exit(1)
		}
		return
	}
	result, err := solidgen.Run(config)
	if err != nil {
		_, _ = fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
	_, _ = fmt.Fprintf(os.Stdout, "Solid features: %d; generated files: %d\n", result.Features, len(result.Files))
}

func readProfile(path string) (*entitlements.BuildProfile, error) {
	file, err := os.Open(path)
	if err != nil {
		return nil, err
	}
	defer func() { _ = file.Close() }()
	profile, err := entitlements.ReadBuildProfile(file)
	if err != nil {
		return nil, fmt.Errorf("read Solid build profile %q: %w", path, err)
	}
	return profile, nil
}

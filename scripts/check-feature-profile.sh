#!/usr/bin/env bash
set -euo pipefail
root=$(cd "$(dirname "${BASH_SOURCE[0]}")/.." && pwd)
fixture=$(mktemp -d)
trap 'rm -rf "$fixture"' EXIT

cd "$fixture"
export GOWORK=off
go mod init example.com/sealed-profile
cp "$root/go.sum" go.sum
go mod edit -require=github.com/iota-uz/iota-sdk@v0.0.0 -replace="github.com/iota-uz/iota-sdk=$root"
ln -s "$root/web/client-host/node_modules" node_modules

cat > features.go <<'GO'
package profilefixture

import (
	"github.com/iota-uz/iota-sdk/pkg/clienthost/solid"
	"github.com/iota-uz/iota-sdk/pkg/composition"
)

//go:noinline
func reports(b *composition.Builder) error {
	screen := solid.Import[struct{}]("./Reports.tsx", solid.WithFeature(FeatureReports))
	composition.ProvideFunc(b, func() string { return screen.FeatureID() + ":PROFILE_REPORTS_GO_PAYLOAD" })
	return nil
}

type claimsMounted string

//go:noinline
func claims(b *composition.Builder) error {
	screen := solid.Import[struct{}]("./Claims.tsx", solid.WithFeature(FeatureClaims))
	composition.ProvideFunc(b, func() claimsMounted { return claimsMounted(screen.FeatureID() + ":PROFILE_CLAIMS_GO_PAYLOAD") })
	return nil
}
GO
cat > features_test.go <<'GO'
package profilefixture

import (
	"embed"
	"testing"

	"github.com/iota-uz/iota-sdk/pkg/composition"
)

type app struct{}

func (app) LocaleFS() []*embed.FS { return nil }
func (app) Descriptor() composition.Descriptor { return composition.Descriptor{Name: "product"} }
func (app) Build(b *composition.Builder) error {
	if IncludeClaims {
		if err := composition.ForFeature(b, FeatureClaims, claims); err != nil {
			return err
		}
	}
	if IncludeReports {
		return composition.ForFeature(b, FeatureReports, reports)
	}
	return nil
}

func TestComposition(t *testing.T) {
	engine := composition.NewEngine()
	if err := engine.Register(app{}); err != nil {
		t.Fatal(err)
	}
	ctx := composition.NewBuildContext(nil, composition.WithEntitlementPolicy(composition.NewEntitlementPolicy(Profile(), nil)))
	container, err := engine.Compile(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if _, err = composition.Resolve[claimsMounted](container); err != nil {
		t.Fatal(err)
	}
	if _, err = composition.Resolve[string](container); composition.IsNotProvided(err) != !IncludeReports {
		t.Fatalf("reports provider resolution: %v", err)
	}
}
GO
cat > Claims.tsx <<'TS'
export default function Claims() { return <main>PROFILE_CLAIMS_JS_PAYLOAD</main> }
TS
cat > Reports.tsx <<'TS'
export default function Reports() { return <main>PROFILE_REPORTS_JS_PAYLOAD</main> }
TS
cat > index.html <<'HTML'
<!doctype html><html><head><title>Release profile check</title></head><body><script type="module" src="/entry.ts"></script></body></html>
HTML
cat > entry.ts <<'TS'
import { mountSolidFeatureCatalogFromDocument } from '@iota-uz/sdk/solid'
import { solidFeatures } from './solid-features.generated'
mountSolidFeatureCatalogFromDocument({ catalog: solidFeatures })
TS
cat > vite.config.mjs <<'JS'
import solid from 'vite-plugin-solid'
export default { plugins: [solid()] }
JS

for reports in false true; do
  printf '{"name":"fixture","features":{"claims":true,"reports":%s}}\n' "$reports" > profile.json
  (cd "$root" && go run ./cmd/iota-profile -package profilefixture -profile "$fixture/profile.json") > profile.generated.go
  go list -mod=mod ./... >/dev/null
  (cd "$root" && go run ./cmd/iota-solid -module "$fixture" -catalog solid-features.generated.ts -profile "$fixture/profile.json")
  go test -c -o fixture.test
  ./fixture.test
  go tool nm fixture.test > symbols.txt
  "$root/web/client-host/node_modules/.bin/vite" build

  grep -Fq 'example.com/sealed-profile.claims' symbols.txt
  grep -aFq 'PROFILE_CLAIMS_GO_PAYLOAD' fixture.test
  grep -qr 'PROFILE_CLAIMS_JS_PAYLOAD' dist/
  if [ "$reports" = true ]; then
    grep -Fq 'example.com/sealed-profile.reports' symbols.txt
    grep -aFq 'PROFILE_REPORTS_GO_PAYLOAD' fixture.test
    grep -qr 'PROFILE_REPORTS_JS_PAYLOAD' dist/
  elif grep -Fq 'example.com/sealed-profile.reports' symbols.txt ||
       grep -aFq 'PROFILE_REPORTS_GO_PAYLOAD' fixture.test ||
       grep -qr 'PROFILE_REPORTS_JS_PAYLOAD' dist/; then
    echo "Disabled reports feature leaked into build artifacts" >&2
    exit 1
  fi
done

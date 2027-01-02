# AGENTS.md - IOTA SDK Guide

## Overview
DO NOT COMMENT EXECESSIVELY. Instead, write clear and concise code that is self-explanatory.

## Design Philosophy
iota-sdk is a general purpose ERP building engine/solution. When designing anything inside iota-sdk:
- Make it extensible, generalizable, and customizable
- Prefer interfaces over concrete structs at boundaries
- Apply dependency inversion and inject interfaces
- Keep domain and services decoupled from infrastructure details

## SDK and consumer ownership

Before adding a consumer workaround for shared SDK behavior, trace the SDK API,
available extension points, and affected consumers. Fix a reusable capability or
invariant in the SDK; when a consumer exposed the defect, validate the fix in
that consumer's preview workflow. Keep product-specific policy and workflow in
the consumer. Decide from the actual ownership boundary, not from which
repository first exposed the defect.

## Module Architecture

Each module follows a strict **Domain-Driven Design (DDD)** pattern with clear layer separation:

```
modules/{module}/
├── domain/                     # Pure business logic
│   ├── aggregates/{entity}/    # Complex business entities
│   │   ├── {entity}.go         # Entity interface
│   │   ├── {entity}_impl.go    # Entity implementation
│   │   ├── {entity}_events.go  # Domain events
│   │   └── {entity}_repository.go # Repository interface
│   ├── entities/{entity}/      # Simpler domain entities
│   └── value_objects/          # Immutable domain concepts
├── infrastructure/             # External concerns
│   └── persistence/
│       ├── models/models.go    # Database models
│       ├── {entity}_repository.go # Repository implementations
│       ├── {module}_mappers.go # Domain-to-DB mapping
│       ├── schema/{module}-schema.sql # SQL schema
│       └── setup_test.go       # Test utilities
├── services/                   # Business logic orchestration
│   ├── {entity}_service.go     # Service implementation
│   ├── {entity}_service_test.go # Service tests
│   └── setup_test.go           # Test setup
├── presentation/               # UI and API layer
│   ├── controllers/
│   │   ├── {entity}_controller.go # HTTP handlers
│   │   ├── {entity}_controller_test.go # Controller tests
│   │   ├── dtos/{entity}_dto.go # Data transfer objects
│   │   └── setup_test.go       # Test utilities
│   ├── templates/
│   │   ├── pages/{entity}/     # Entity-specific pages
│   │   │   ├── list.templ      # List view
│   │   │   ├── edit.templ      # Edit form
│   │   │   └── new.templ       # Create form
│   │   └── components/         # Reusable UI components
│   ├── viewmodels/             # Presentation models
│   ├── mappers/mappers.go      # Domain-to-presentation mapping
│   └── locales/                # Internationalization
│       ├── en.json             # English translations
│       ├── ru.json             # Russian translations
│       └── uz.json             # Uzbek translations
├── module.go                   # Module registration
├── links.go                    # Navigation items
└── permissions/constants.go    # RBAC permissions
```

## Creating New Entities (Repositories, Services, Controllers)

### 1. Domain Layer
- Create domain entity in `modules/{module}/domain/aggregates/{entity_name}/`
- Define repository interface with CRUD operations and domain events
- Follow existing patterns (see `payment_category` or `expense_category`)

### 2. Infrastructure Layer
- Add database model to `modules/{module}/infrastructure/persistence/models/models.go`
- Create repository implementation in `modules/{module}/infrastructure/persistence/{entity_name}_repository.go`
- Add domain-to-database mappers in `modules/{module}/infrastructure/persistence/{module}_mappers.go`

### 3. Service Layer
- Create service in `modules/{module}/services/{entity_name}_service.go`
- Include event publishing and business logic methods
- Follow constructor pattern: `NewEntityService(repo, eventPublisher)`

### 4. Presentation Layer
- Create DTOs in `modules/{module}/presentation/controllers/dtos/{entity_name}_dto.go`
- Create controller in `modules/{module}/presentation/controllers/{entity_name}_controller.go`
- Create viewmodel in `modules/{module}/presentation/viewmodels/{entity_name}_viewmodel.go`
- Add mapper in `modules/{module}/presentation/mappers/mappers.go`

### 5. Templates (if needed)
- Create templ files in `modules/{module}/presentation/templates/pages/{entity_name}/`
- Common templates: `list.templ`, `edit.templ`, `new.templ`
- Run `templ generate` after creating/modifying .templ files

### 6. Localization
- Add translations to all locale files in `modules/{module}/presentation/locales/`
- Include NavigationLinks, Meta (titles), List, and Single sections

### 7. Registration
- Add navigation item to `modules/{module}/links.go`
- Register the module in `modules/{module}/component.go`:
  - Register repositories and services with `composition.ProvideFunc(...)` — the reflection injector resolves each constructor parameter from the container by type (no manual lookup)
  - Use `composition.ProvideFuncAs[Interface]` when a constructor returns a concrete type but you want the provider keyed by an interface
  - Add controllers with `composition.ContributeControllersFunc(...)` or `composition.AddControllers(...)` for pre-built instances
  - Attach static contributions via `composition.AddNavItems`, `composition.AddQuickLinks`, `composition.AddHashFS`
  - Declare locale files on the component itself via the required `LocaleFS()` method; the engine wires them automatically.

### 8. Verification
- Run `go vet ./...` to verify compilation
- Run `templ generate && just css` if templates were modified

## Technology Stack

- **Backend**: Go 1.24.10, IOTA SDK framework, GraphQL
- **Database**: PostgreSQL 13+ (multi-tenant with organization_id)
- **Frontend**: HTMX + Alpine.js + Templ + Tailwind CSS
- **Auth**: Cookie-based sessions with RBAC

## Core Rules

- **Multi-tenant isolation**: Always include `tenant_id` in WHERE clauses
- **Error handling**: Use `pkg/serrors` - `serrors.Wrap(op, err)` pattern
- **HTMX**: Check `htmx.IsHxRequest(r)`, use `htmx.SetTrigger(w, "event", payload)`
- **Templ**: Edit `.templ` sources, not generated `*_templ.go` files. Inspect generated diffs or compiler errors when validating a change, and exclude unrelated generator churn.

## Tool Use
- DO NOT USE `sed` for file manipulation
- For code navigation, use symbol references/definitions when available; use `rg --files` for paths and `rg` for text.

## Build/Lint/Test Commands

## SDK release workflow

Every SDK PR adds `.changes/<name>.json` with `bump` set to `patch`, `minor`, or
`major` and a non-empty `summary`. Existing declarations are append-only. When
the only pending declarations are `none`, the release fails with
`no releasable changes`.

For SDK work needed by a Plot consumer card, create an issue in
`iota-uz/iota-sdk`, enqueue it with `auto_merge: true`, and wait for
`until issue_done`. The Plot GitHub App merges the SDK card's PR once CI, QA,
and code review pass. Let Plot handle the merge automatically.

Then wait with `until release_contains {repository: "iota-uz/iota-sdk", pr}`
using the merged SDK PR number. If no `vX.Y.Z` tag contains the PR, Plot
dispatches `release.yml` once with `sdk_pr` set to that number. A failed release
escalates when the waiting card's deadline expires. Manual dispatch is also
available. Do not push version tags manually.

PRs run service-free checks, and the release runs full CI on an immutable
candidate before publication. Use `sdk-tools sdk use <SDK-PR>` for preview and
`sdkctl promote` to join an active release or reuse a ready release and update
local production dependencies. See [docs/sdk-releases.md](docs/sdk-releases.md).

## Quality commands

### Code Quality Commands:
- Format Go code and templates: `just fix fmt`
- Organize and format Go imports: `just fix imports`
- Lint code (check unused variables/functions): `just check lint`
- Check translation files: `just check tr`

### Other Commands:
- After changes to css or .templ files: `templ generate && just css`
- After changes to Go code: `go vet ./...`
- **Never run `go build`** - use `go vet` instead
- Run all tests: `just test -v` or `go test -v ./...`
- Run single test: `go test -v ./path/to/package -run TestName`
- Run specific subtest: `go test -v ./path/to/package -run TestName/SubtestName`
- Apply migrations: `just db migrate up`

## Local browser sign-in for agents

For manual browser verification against a local development database, use the
SDK's `agent sign-in --user <ID-or-email> --next /internal/path --output json`
CLI command and open the returned URL in the agent's browser within one minute.
Each link works once; issue a fresh one for retries or another account. Choose
an existing user with the roles required by the task; their permissions remain
unchanged.

Both CLI and server require `-tags dev`, `APP_ENVIRONMENT=development`, and
`AGENT_SIGNIN_ENABLED=true`, the same OS user, loopback origin and tenant.
Read [docs/agent-sign-in.md](docs/agent-sign-in.md) for setup, controller
registration, and consumer CLI integration. Use this flow only for local
development.

## E2E Testing

```bash
just e2e run      # Interactive UI mode
just e2e ci       # Headless CI mode
cd e2e && npx playwright test tests/module/specific.spec.ts  # Single test
```

## Pull request screenshots

- Attach images only with `gh pr create|edit|comment --attach './shot.png#Description'`.
- Never create a branch, release or commit to host pull request images.

## Code Style Guidelines
- Use `go fmt` for formatting. Do not indent code manually.
- Use Go v1.24.10 and follow standard Go idioms
- File organization: group related functionality in modules/ or pkg/ directories
- Naming: use camelCase for variables, PascalCase for exported functions/types
- Testing: table-driven tests with descriptive names (TestFunctionName_Scenario), use the `require` and `assert` packages from `github.com/stretchr/testify`
- Error handling: use `pkg/serrors` with pattern `serrors.Wrap(op, err)` for standard error types
- When writing a mapper function, always use utilities from `pkg/mapping` to ensure consistency
- Type safety: use strong typing and avoid interface{} where possible
- Follow existing patterns for database operations with jmoiron/sqlx
- For UI components, follow the existing templ/htmx patterns

## UI Implementation Guidelines

- Use `pkg/htmx` for all UI interactions
- Use existing components from `components/` package before creating new ones

### HTMX Best Practices
- Use `htmx.IsHxRequest(r)` to check if a request is from HTMX
- Use `htmx.SetTrigger(w, "eventName", payload)` for setting HTMX response triggers

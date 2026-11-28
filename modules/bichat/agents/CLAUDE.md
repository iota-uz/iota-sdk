# BiChat Agents

Default agent implementations for the BiChat module.

## DefaultBIAgent

Pre-configured BI agent with SQL, schema, visualization, and HITL tools.

### Quick Start

```go
import (
    bichatagents "github.com/iota-uz/iota-sdk/modules/bichat/agents"
    bichatsql "github.com/iota-uz/iota-sdk/pkg/bichat/sql"
    "github.com/iota-uz/iota-sdk/pkg/composables"
)

executor := bichatsql.NewSafeQueryExecutor(dbPool,
    bichatsql.BIChatDefaults(composables.UseTenantID)...,
)
agent, err := bichatagents.NewDefaultBIAgent(executor,
    bichatagents.WithSchemaAllowlist([]string{"public"}),
)
```

### What the executor refuses

Every `SafeQueryExecutor` reads model SQL with one PostgreSQL-order lexer
(comments, nested block comments, `E''` and plain literals under both
`standard_conforming_strings` settings, dollar quotes, quoted identifiers) and
refuses, before anything reaches the database:

- writes (`INSERT`, `UPDATE`, ...), `COPY`, `SET ROLE`, `SET SESSION
  AUTHORIZATION`, and statements that do not start with `SELECT`, `WITH`,
  `VALUES` or `EXPLAIN` (`SET`, `RESET`, `DO`, `SHOW`, ...);
- a second statement after `;` (`ErrMultipleStatements`);
- calls, however quoted, cased, schema-qualified or spaced, of `set_config`
  (it would rebind `app.tenant_id`, the tenant scope the executor sets), the
  large-object family (`lo_*`, `loread`, `lowrite`), functions that run SQL
  text (`query_to_xml*`, `cursor_to_xml*`, `ts_stat`, `ts_rewrite`, `dblink*`,
  `crosstab*`, `connectby`, `xpath_table`) and the server file readers
  (`pg_read_file`, `pg_ls_*`, ...);
- `U&"..."` identifiers.

`BIChatDefaults` adds the system catalog policy: `information_schema`, `pg_*`
relations and functions (a `pg_*` alias written with `AS` is allowed), `reg*`
casts, catalog helpers, `row_security_active`, `currval`/`nextval`/`setval`,
`inet_server_*`/`inet_client_*`, `search_path` outside a string,
`current_setting` with anything but one plain literal that is not
`search_path`, `U&` strings, and block comments outside string literals.
`version()`, `current_database()`, `current_user` and `session_user` stay
available. A column whose name starts with `pg_` is still refused: without a
parser it cannot be told from a catalog reference. Keep the database role's
grants as the real boundary.

### With Optional Features

```go
import (
    bichatagents "github.com/iota-uz/iota-sdk/modules/bichat/agents"
    "github.com/iota-uz/iota-sdk/pkg/bichat/storage"
    "github.com/iota-uz/iota-sdk/pkg/bichat/tools/export"
)

// Create file storage for exports
fileStorage, _ := storage.NewLocalFileStorage("/var/lib/bichat/exports", "https://example.com/exports")

// Create export tools
excelTool := export.NewExportToExcelTool(
    export.WithOutputDir("/var/lib/bichat/exports"),
    export.WithBaseURL("https://example.com/exports"),
)
pdfTool := export.NewExportToPDFTool("http://gotenberg:3000", fileStorage)

// Create agent with optional features
agent, _ := bichatagents.NewDefaultBIAgent(
    executor,
    bichatagents.WithKBSearcher(kbSearcher),           // Add KB search
    bichatagents.WithExportTools(excelTool, pdfTool),  // Add Excel/PDF export
    bichatagents.WithModel("gpt-5.2"),                   // Custom model
    bichatagents.WithCodeInterpreter(true),            // Enable Python execution
    bichatagents.WithAgentRegistry(registry),          // Multi-agent delegation
)
```

## Available Tools

**Core (always enabled)**:
- `get_current_time` - Current date/time
- `schema_list` - List database tables
- `schema_describe` - Describe table schema
- `sql_execute` - Execute read-only SQL (max 1000 rows, 30s timeout)
- `draw_chart` - Create chart visualizations
- `ask_user_question` - HITL questions

**Optional**:
- `kb_search` - Requires `WithKBSearcher(kbSearcher)`
- `export_data_to_excel` - Requires `WithExportTools(excelTool, ...)`
- `export_to_pdf` - Requires `WithExportTools(..., pdfTool)`
- `code_interpreter` - Requires `WithCodeInterpreter(true)`
- `task` - Requires `WithAgentRegistry(registry)` for delegation

## Configuration

- **Name**: `bi_agent`
- **Model**: `gpt-6.0-sol` (customizable)
- **Isolation**: Isolated (no parent context access)
- **Completion**: implicit stop (model returns no tool calls)

## Safety Constraints

- Only SELECT and WITH...SELECT queries allowed
- Results limited to 1000 rows
- Query timeout: 30 seconds
- Table/column names validated before execution
- No INSERT/UPDATE/DELETE via sql_execute

## Testing

```bash
go test ./modules/bichat/agents -v
go test ./modules/bichat/agents -cover
```

## Integration

```go
biAgent, _ := bichatagents.NewDefaultBIAgent(executor)

// Register with registry
registry := agents.NewAgentRegistry()
registry.Register(biAgent)

// Use with executor
executor := agents.NewExecutor(biAgent, modelClient)
result, err := executor.Execute(ctx, "Show sales trends")
```

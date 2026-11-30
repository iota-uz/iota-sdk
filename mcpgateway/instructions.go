package mcpgateway

import (
	"fmt"
	"strings"
	"unicode/utf8"

	"github.com/iota-uz/iota-sdk/pkg/serrors"
)

// MaxInstructionsChars is the strict ceiling on MCP server instructions so
// initialize payloads stay concise and predictable for every client.
const MaxInstructionsChars = 2040

const (
	defaultReportFirstRule = "Report-First: Always use built-in reports (reports_list, reports_run, reports_drill) for financial metrics, KPIs, and summaries instead of recomputing totals from raw rows. Cite the report basis and drill tokens."
	defaultTerminologyRule = "UI Terminology: Refer to entities, fields, enums, reports, and screens using the user's localized UI labels and navigation paths from app://glossary or help — never raw snake_case machine IDs."
)

// InstructionsConfig configures the server-level MCP instructions string.
type InstructionsConfig struct {
	AppName         string
	About           string
	EntryPoints     []string
	ReportFirstNote string
	TerminologyNote string
	Extra           []string
}

// BuildInstructions builds compact MCP server instructions including the
// Report-First guardrail and UI-terminology rule, strictly enforcing the
// MaxInstructionsChars (2040) limit.
func BuildInstructions(cfg InstructionsConfig) (string, error) {
	const op serrors.Op = "mcpgateway.BuildInstructions"

	var lines []string
	header := strings.TrimSpace(cfg.AppName)
	about := strings.TrimSpace(cfg.About)
	switch {
	case header != "" && about != "":
		lines = append(lines, header+": "+about)
	case header != "":
		lines = append(lines, header)
	case about != "":
		lines = append(lines, about)
	}

	if len(cfg.EntryPoints) > 0 {
		lines = append(lines, "Entry points: "+strings.Join(cfg.EntryPoints, ", ")+". Start with help({topic: \"catalog\"}) or read app://glossary.")
	}

	reportRule := strings.TrimSpace(cfg.ReportFirstNote)
	if reportRule == "" {
		reportRule = defaultReportFirstRule
	}
	lines = append(lines, "- "+reportRule)

	termRule := strings.TrimSpace(cfg.TerminologyNote)
	if termRule == "" {
		termRule = defaultTerminologyRule
	}
	lines = append(lines, "- "+termRule)

	for _, extra := range cfg.Extra {
		if s := strings.TrimSpace(extra); s != "" {
			lines = append(lines, "- "+s)
		}
	}

	out := strings.Join(lines, "\n")
	if n := utf8.RuneCountInString(out); n > MaxInstructionsChars {
		return "", serrors.New(serrors.Invalid,
			fmt.Sprintf("server instructions length %d exceeds max %d chars", n, MaxInstructionsChars)).WithOp(op)
	}
	return out, nil
}

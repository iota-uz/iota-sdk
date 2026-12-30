// Package artifacts provides this package.
package artifacts

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"os"
	"slices"
	"strings"
	"time"

	tools "github.com/iota-uz/iota-sdk/pkg/bichat/tools"

	"github.com/google/uuid"
	corepersistence "github.com/iota-uz/iota-sdk/modules/core/infrastructure/persistence"
	"github.com/iota-uz/iota-sdk/pkg/bichat/agents"
	"github.com/iota-uz/iota-sdk/pkg/bichat/domain"
	"github.com/iota-uz/iota-sdk/pkg/bichat/storage"
	"github.com/iota-uz/iota-sdk/pkg/bichat/types"
)

const artifactReaderMaxArtifacts = 5000

// PDFFallbackReader is an optional OCR/LLM fallback for scanned PDFs.
type PDFFallbackReader interface {
	ExtractPDFText(ctx context.Context, filename string, content []byte) (string, error)
}

type ArtifactReaderTool struct {
	repo           domain.ChatRepository
	fileStorage    storage.FileStorage
	pdfFallback    PDFFallbackReader
	maxOutputChars int
}

type ArtifactReaderOption func(*ArtifactReaderTool)

func WithArtifactReaderMaxOutputChars(maxChars int) ArtifactReaderOption {
	return func(t *ArtifactReaderTool) {
		if maxChars > 0 {
			t.maxOutputChars = maxChars
		}
	}
}

func WithArtifactReaderPDFFallback(fallback PDFFallbackReader) ArtifactReaderOption {
	return func(t *ArtifactReaderTool) {
		t.pdfFallback = fallback
	}
}

func NewArtifactReaderTool(repo domain.ChatRepository, fileStorage storage.FileStorage, opts ...ArtifactReaderOption) *ArtifactReaderTool {
	tool := &ArtifactReaderTool{
		repo:           repo,
		fileStorage:    fileStorage,
		maxOutputChars: artifactReaderMaxOutputSize,
	}
	for _, opt := range opts {
		opt(tool)
	}
	return tool
}

func (t *ArtifactReaderTool) Name() string {
	return "artifact_reader"
}

func (t *ArtifactReaderTool) Description() string {
	return "List and read artifacts attached to the current chat session (uploaded files, charts, exports). " +
		"When user files are attached, inspect them with this tool before answering. " +
		"Use action=\"list\" to discover available artifacts in the session; use action=\"read\" with artifact_id or artifact_name to read content. " +
		"For chart artifacts use mode=\"spec\" to read chart metadata/spec."
}

func (t *ArtifactReaderTool) Parameters() map[string]any {
	return map[string]any{
		"type": "object",
		"properties": map[string]any{
			"action": map[string]any{
				"type":        "string",
				"enum":        []string{"list", "read"},
				"description": "list: discover artifacts in session; read: read content by artifact_id or artifact_name (use mode=spec for chart metadata)",
			},
			"artifact_id": map[string]any{
				"type":        "string",
				"description": "UUID, required for read when artifact_name is not provided",
			},
			"artifact_name": map[string]any{
				"type":        "string",
				"description": "Optional exact artifact name for read (supports renamed artifacts)",
			},
			"page": map[string]any{
				"type":    "integer",
				"minimum": 1,
				"default": artifactReaderDefaultPage,
			},
			"page_size": map[string]any{
				"type":    "integer",
				"minimum": artifactReaderMinPageSize,
				"maximum": artifactReaderMaxPageSize,
				"default": artifactReaderDefaultSize,
			},
			"mode": map[string]any{
				"type":    "string",
				"enum":    []string{"default", "spec", "visual"},
				"default": "default",
			},
		},
		"required": []string{"action"},
	}
}

type artifactReaderInput struct {
	Action       string `json:"action"`
	ArtifactID   string `json:"artifact_id"`
	ArtifactName string `json:"artifact_name"`
	Page         int    `json:"page"`
	PageSize     int    `json:"page_size"`
	Mode         string `json:"mode"`
}

// CallStructured executes the artifact reader operation and returns a structured result.
func (t *ArtifactReaderTool) CallStructured(ctx context.Context, input string) (*types.ToolResult, error) {
	params, err := agents.ParseToolInput[artifactReaderInput](input)
	if err != nil {
		return &types.ToolResult{
			CodecID: types.CodecToolError,
			Payload: types.ToolErrorPayload{
				Code:    string(tools.ErrCodeInvalidRequest),
				Message: "failed to parse input: " + err.Error(),
				Hints:   []string{tools.HintCheckRequiredFields},
			},
		}, agents.ErrStructuredToolOutput
	}

	if t.repo == nil {
		return &types.ToolResult{
			CodecID: types.CodecToolError,
			Payload: types.ToolErrorPayload{
				Code:    string(tools.ErrCodeServiceUnavailable),
				Message: "Repository is not configured.",
				Hints:   []string{tools.HintCheckConnection},
			},
		}, nil
	}

	sessionID, ok := agents.UseRuntimeSessionID(ctx)
	if !ok {
		return &types.ToolResult{
			CodecID: types.CodecToolError,
			Payload: types.ToolErrorPayload{
				Code:    string(tools.ErrCodeInvalidRequest),
				Message: "Session context is unavailable for artifact lookup.",
				Hints:   []string{"Ensure the agent is running in a session context"},
			},
		}, nil
	}

	action := strings.ToLower(strings.TrimSpace(params.Action))
	page := clampPage(params.Page)
	pageSize := clampPageSize(params.PageSize)
	mode := strings.ToLower(strings.TrimSpace(params.Mode))
	if mode == "" {
		mode = "default"
	}

	switch action {
	case "list":
		return t.listArtifactsStructured(ctx, sessionID, page, pageSize)
	case "read":
		return t.readArtifactStructured(
			ctx,
			sessionID,
			strings.TrimSpace(params.ArtifactID),
			strings.TrimSpace(params.ArtifactName),
			page,
			pageSize,
			mode,
		)
	default:
		return &types.ToolResult{
			CodecID: types.CodecToolError,
			Payload: types.ToolErrorPayload{
				Code:    string(tools.ErrCodeInvalidRequest),
				Message: "Invalid action. Use action=\"list\" or action=\"read\".",
				Hints:   []string{tools.HintCheckRequiredFields},
			},
		}, nil
	}
}

// Call executes the artifact reader operation (delegates to CallStructured).
func (t *ArtifactReaderTool) Call(ctx context.Context, input string) (string, error) {
	return tools.FormatStructuredResult(t.CallStructured(ctx, input))
}

func (t *ArtifactReaderTool) listArtifactsStructured(ctx context.Context, sessionID uuid.UUID, page, pageSize int) (*types.ToolResult, error) {
	artifacts, err := t.repo.GetSessionArtifacts(ctx, sessionID, domain.ListOptions{
		Limit:  artifactReaderMaxArtifacts,
		Offset: 0,
	})
	if err != nil {
		return &types.ToolResult{
			CodecID: types.CodecToolError,
			Payload: types.ToolErrorPayload{
				Code:    string(tools.ErrCodeQueryError),
				Message: fmt.Sprintf("Failed to list artifacts: %v", err),
				Hints:   []string{tools.HintRetryLater},
			},
		}, err
	}

	hitCap := len(artifacts) >= artifactReaderMaxArtifacts
	artifacts = slices.DeleteFunc(artifacts, isShownTable)
	total := len(artifacts)
	pages := 1
	if total > 0 {
		pages = (total + pageSize - 1) / pageSize
	}

	if page > pages && pages > 0 {
		return &types.ToolResult{
			CodecID: types.CodecArtifactList,
			Payload: types.ArtifactListPayload{
				Page:       page,
				TotalPages: pages,
				Artifacts:  []types.ArtifactEntry{},
				HasNext:    false,
				HitCap:     hitCap,
			},
		}, nil
	}

	start := (page - 1) * pageSize
	if start < 0 {
		start = 0
	}
	if start > total {
		start = total
	}
	end := start + pageSize
	if end > total {
		end = total
	}

	entries := make([]types.ArtifactEntry, 0, end-start)
	for _, artifact := range artifacts[start:end] {
		entries = append(entries, types.ArtifactEntry{
			ID:        artifact.ID().String(),
			Type:      string(artifact.Type()),
			Name:      artifact.Name(),
			MimeType:  artifact.MimeType(),
			SizeBytes: artifact.SizeBytes(),
			CreatedAt: artifact.CreatedAt().UTC().Format(time.RFC3339),
		})
	}

	hasNext := page < pages

	return &types.ToolResult{
		CodecID: types.CodecArtifactList,
		Payload: types.ArtifactListPayload{
			Page:       page,
			TotalPages: pages,
			Artifacts:  entries,
			HasNext:    hasNext,
			HitCap:     hitCap,
		},
	}, nil
}

// isShownTable reports a table of an answer. It keeps rows for the reader's
// screen, some of which the model has never been given, so it is neither listed
// nor read; the file of a report is an artifact of its own.
func isShownTable(artifact domain.Artifact) bool {
	return artifact.Type() == domain.ArtifactTypeTable && artifact.UploadID() == nil && strings.TrimSpace(artifact.URL()) == ""
}

func (t *ArtifactReaderTool) readArtifactStructured(
	ctx context.Context,
	sessionID uuid.UUID,
	artifactID string,
	artifactName string,
	page,
	pageSize int,
	mode string,
) (*types.ToolResult, error) {
	artifact, err := t.resolveArtifact(ctx, sessionID, artifactID, artifactName)
	if err != nil {
		return &types.ToolResult{ //nolint:nilerr // resolution error is surfaced as a structured ToolResult; callers receive CodecToolError payload instead of a Go error
			CodecID: types.CodecToolError,
			Payload: types.ToolErrorPayload{
				Code:    string(tools.ErrCodeInvalidRequest),
				Message: err.Error(),
				Hints:   []string{tools.HintCheckRequiredFields, "Use action=\"list\" to discover available artifact names and IDs"},
			},
		}, nil
	}

	if isShownTable(artifact) {
		return &types.ToolResult{
			CodecID: types.CodecToolError,
			Payload: types.ToolErrorPayload{
				Code:    string(tools.ErrCodeInvalidRequest),
				Message: "This table is shown to the user and has no file to read.",
				Hints:   []string{"Read the exported file of the report, or run the query again"},
			},
		}, nil
	}

	if artifact.Type() == domain.ArtifactTypeChart {
		return t.readChartArtifactStructured(artifact, mode)
	}

	data, err := t.readArtifactData(ctx, artifact)
	if err != nil {
		return &types.ToolResult{
			CodecID: types.CodecToolError,
			Payload: types.ToolErrorPayload{
				Code:    string(tools.ErrCodeServiceUnavailable),
				Message: fmt.Sprintf("Failed to open artifact content: %v", err),
				Hints:   []string{tools.HintCheckConnection, tools.HintRetryLater},
			},
		}, err
	}

	content, err := t.extractArtifactContent(ctx, artifact, data)
	if err != nil {
		return &types.ToolResult{
			CodecID: types.CodecToolError,
			Payload: types.ToolErrorPayload{
				Code:    string(tools.ErrCodeInvalidRequest),
				Message: fmt.Sprintf("Could not extract content: %v", err),
				Hints:   []string{"File format may not be supported or file may be corrupted"},
			},
		}, nil
	}

	lines := normalizeToLines(content)
	window := paginateLines(lines, page, pageSize)

	pageContent := ""
	if !window.OutOfRange && len(window.Lines) > 0 {
		pageContent = strings.Join(window.Lines, "\n")
	}

	return &types.ToolResult{
		CodecID: types.CodecArtifactContent,
		Payload: types.ArtifactContentPayload{
			ID:         artifact.ID().String(),
			Type:       string(artifact.Type()),
			Name:       artifact.Name(),
			MimeType:   artifact.MimeType(),
			Page:       window.Page,
			TotalPages: window.TotalPages,
			PageSize:   window.PageSize,
			Content:    pageContent,
			HasNext:    window.HasNext,
			OutOfRange: window.OutOfRange,
		},
	}, nil
}

func (t *ArtifactReaderTool) resolveArtifact(
	ctx context.Context,
	sessionID uuid.UUID,
	artifactID string,
	artifactName string,
) (domain.Artifact, error) {
	if artifactID != "" {
		id, err := uuid.Parse(artifactID)
		if err != nil {
			return nil, fmt.Errorf("artifact_id must be a valid UUID")
		}

		artifact, err := t.repo.GetArtifact(ctx, id)
		if err != nil {
			return nil, fmt.Errorf("failed to read artifact: %v", err)
		}
		if artifact.SessionID() != sessionID {
			return nil, fmt.Errorf("access denied: artifact is not in the current session")
		}
		return artifact, nil
	}

	if artifactName == "" {
		return nil, fmt.Errorf("action=\"read\" requires artifact_id or artifact_name")
	}

	artifacts, err := t.repo.GetSessionArtifacts(ctx, sessionID, domain.ListOptions{
		Limit:  artifactReaderMaxArtifacts,
		Offset: 0,
	})
	if err != nil {
		return nil, fmt.Errorf("failed to list artifacts: %v", err)
	}

	var matches []domain.Artifact
	for _, artifact := range artifacts {
		if !isShownTable(artifact) && strings.EqualFold(strings.TrimSpace(artifact.Name()), artifactName) {
			matches = append(matches, artifact)
		}
	}

	if len(matches) == 0 {
		return nil, fmt.Errorf("artifact with name %q was not found in this session", artifactName)
	}
	if len(matches) > 1 {
		ids := make([]string, 0, len(matches))
		for _, artifact := range matches {
			ids = append(ids, artifact.ID().String())
		}
		return nil, fmt.Errorf(
			"multiple artifacts share name %q; use artifact_id instead (matches: %s)",
			artifactName,
			strings.Join(ids, ", "),
		)
	}

	return matches[0], nil
}

func (t *ArtifactReaderTool) readArtifactData(ctx context.Context, artifact domain.Artifact) ([]byte, error) {
	if artifact.UploadID() != nil {
		uploadRepo := corepersistence.NewUploadRepository()
		found, err := uploadRepo.GetByIDs(ctx, []uint{uint(*artifact.UploadID())})
		if err != nil {
			return nil, err
		}
		if len(found) == 0 {
			return nil, fmt.Errorf("upload not found")
		}
		return os.ReadFile(found[0].Path())
	}

	if t.fileStorage == nil {
		return nil, fmt.Errorf("file storage is not configured")
	}
	if strings.TrimSpace(artifact.URL()) == "" {
		return nil, fmt.Errorf("artifact has no file URL")
	}

	rc, err := t.fileStorage.Get(ctx, artifact.URL())
	if err != nil {
		return nil, err
	}
	defer func() { _ = rc.Close() }()
	return io.ReadAll(rc)
}

func (t *ArtifactReaderTool) readChartArtifactStructured(artifact domain.Artifact, mode string) (*types.ToolResult, error) {
	mode = strings.ToLower(strings.TrimSpace(mode))
	if mode == "" {
		mode = "default"
	}

	if mode == "visual" {
		return &types.ToolResult{
			CodecID: types.CodecToolError,
			Payload: types.ToolErrorPayload{
				Code:    string(tools.ErrCodeInvalidRequest),
				Message: "Chart visual mode is not implemented yet. Use mode=\"spec\".",
				Hints:   []string{"Use mode=\"spec\" or mode=\"default\" to view chart specification"},
			},
		}, nil
	}

	spec, ok := artifact.Metadata()["spec"]
	if !ok {
		spec = map[string]any{}
	}

	specJSON, err := json.MarshalIndent(spec, "", "  ")
	if err != nil {
		return &types.ToolResult{
			CodecID: types.CodecToolError,
			Payload: types.ToolErrorPayload{
				Code:    string(tools.ErrCodeInvalidRequest),
				Message: fmt.Sprintf("Failed to render chart spec: %v", err),
				Hints:   []string{"Chart specification may be malformed"},
			},
		}, nil
	}

	content := "```json\n" + string(specJSON) + "\n```"

	return &types.ToolResult{
		CodecID: types.CodecArtifactContent,
		Payload: types.ArtifactContentPayload{
			ID:         artifact.ID().String(),
			Type:       string(artifact.Type()),
			Name:       artifact.Name(),
			MimeType:   artifact.MimeType(),
			Page:       1,
			TotalPages: 1,
			PageSize:   0,
			Content:    content,
			HasNext:    false,
			OutOfRange: false,
		},
	}, nil
}

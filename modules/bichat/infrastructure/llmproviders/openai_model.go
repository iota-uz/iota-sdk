// Package llmproviders provides this package.
package llmproviders

import (
	"context"
	"encoding/json"
	"errors"
	"net"
	"net/http"
	"net/url"
	"slices"
	"strings"
	"sync"
	"time"

	openai "github.com/openai/openai-go/v3"
	"github.com/openai/openai-go/v3/option"
	"github.com/openai/openai-go/v3/responses"

	"github.com/iota-uz/iota-sdk/pkg/bichat/agents"
	"github.com/iota-uz/iota-sdk/pkg/bichat/domain"
	"github.com/iota-uz/iota-sdk/pkg/bichat/logging"
	"github.com/iota-uz/iota-sdk/pkg/bichat/types"
	"github.com/iota-uz/iota-sdk/pkg/config/stdconfig/bichatconfig"
	"github.com/iota-uz/iota-sdk/pkg/serrors"
)

// OpenAIModel implements the agents.Model interface using OpenAI's Responses API.
// It provides both blocking and streaming modes with native tool support.
type OpenAIModel struct {
	mu                           sync.RWMutex
	client                       *openai.Client
	modelName                    string
	logger                       logging.Logger
	codeInterpreterMemoryLimit   string
	codeInterpreterArtifactLimit int
	artifactResolver             CodeInterpreterArtifactResolver
	imageUploadResolver          OpenAIImageUploadLookup
	reasoningEfforts             []agents.ReasoningEffort
}

// OpenAIModelOption configures an OpenAIModel.
type OpenAIModelOption func(*OpenAIModel)

const (
	defaultCodeInterpreterMemoryLimit = "4g"
	defaultCodeInterpreterFileLimit   = 20
)

// WithModelName creates an OpenAI model with a specific model name, ignoring OPENAI_MODEL env var.
func WithModelName(name string) OpenAIModelOption {
	return func(m *OpenAIModel) {
		if trimmed := strings.TrimSpace(name); trimmed != "" {
			m.modelName = trimmed
		}
	}
}

// WithLogger sets the logger for the OpenAI model.
func WithLogger(logger logging.Logger) OpenAIModelOption {
	return func(m *OpenAIModel) {
		m.logger = logger
	}
}

// WithCodeInterpreterMemoryLimit sets the default memory limit for OpenAI code_interpreter containers.
// Allowed values: "1g", "4g", "16g", "64g".
func WithCodeInterpreterMemoryLimit(limit string) OpenAIModelOption {
	return func(m *OpenAIModel) {
		if normalized, ok := normalizeCodeInterpreterMemoryLimit(limit); ok {
			m.mu.Lock()
			m.codeInterpreterMemoryLimit = normalized
			m.mu.Unlock()
			return
		}
		m.logger.Warn(context.Background(), "invalid code_interpreter memory limit option ignored", map[string]any{
			"provided_limit": limit,
			"allowed_values": []string{"1g", "4g", "16g", "64g"},
		})
	}
}

// WithCodeInterpreterArtifactSource configures artifact lookup and file storage so
// uploaded session artifacts can be passed to code_interpreter as file_ids.
func WithCodeInterpreterArtifactSource(repo domain.ChatRepository, fileStorage CodeInterpreterArtifactStorage) OpenAIModelOption {
	return func(m *OpenAIModel) {
		m.mu.Lock()
		if m.client != nil && repo != nil && fileStorage != nil {
			m.artifactResolver = NewOpenAICodeInterpreterArtifactResolver(m.client, repo, fileStorage, m.logger)
		} else {
			m.artifactResolver = nil
		}
		m.mu.Unlock()
	}
}

// WithCodeInterpreterArtifactLimit sets the max number of session artifacts uploaded
// to OpenAI and attached to code_interpreter per request.
func WithCodeInterpreterArtifactLimit(limit int) OpenAIModelOption {
	return func(m *OpenAIModel) {
		if limit > 0 {
			m.mu.Lock()
			m.codeInterpreterArtifactLimit = limit
			m.mu.Unlock()
		}
	}
}

// WithReasoningEfforts declares the reasoning efforts a request may select for
// this model, replacing those of its catalog entry. A model whose name is not
// in the catalog offers none without it.
func WithReasoningEfforts(efforts ...agents.ReasoningEffort) OpenAIModelOption {
	return func(m *OpenAIModel) {
		m.mu.Lock()
		m.reasoningEfforts = slices.Clone(efforts)
		m.mu.Unlock()
	}
}

// WithImageUploadResolver overrides upload lookup used for image attachments.
func WithImageUploadResolver(resolver OpenAIImageUploadLookup) OpenAIModelOption {
	return func(m *OpenAIModel) {
		m.mu.Lock()
		m.imageUploadResolver = resolver
		m.mu.Unlock()
	}
}

// NewOpenAIModelFromConfig creates a new OpenAI model from a typed bichatconfig.OpenAIConfig.
// Returns an error when APIKey is empty.
func NewOpenAIModelFromConfig(cfg bichatconfig.OpenAIConfig, opts ...OpenAIModelOption) (agents.Model, error) {
	const op serrors.Op = "llmproviders.NewOpenAIModelFromConfig"

	apiKey := strings.TrimSpace(cfg.APIKey)
	if apiKey == "" {
		return nil, serrors.New(serrors.Internal, "OpenAI API key is required (bichat.openai.apikey)").WithOp(op)
	}

	modelName := strings.TrimSpace(cfg.Model)
	if modelName == "" {
		if defaultName, ok := agents.DefaultModelForProvider(agents.ProviderOpenAI); ok {
			modelName = defaultName
		} else {
			modelName = agents.DefaultOpenAIModelSnapshot
		}
	}

	baseURL := strings.TrimSpace(cfg.BaseURL)
	resolveIP := strings.TrimSpace(cfg.ResolveIP)
	clientOptions := []option.RequestOption{
		option.WithAPIKey(apiKey),
	}
	if baseURL != "" {
		clientOptions = append(clientOptions, option.WithBaseURL(baseURL))
	}
	if httpClient, configured, err := newOpenAIHTTPClient(baseURL, resolveIP); err != nil {
		return nil, serrors.WrapContext(op, err, "failed to configure OpenAI HTTP client")
	} else if configured {
		clientOptions = append(clientOptions, option.WithHTTPClient(httpClient))
	}

	client := openai.NewClient(clientOptions...)
	m := &OpenAIModel{
		client:                       &client,
		modelName:                    modelName,
		logger:                       logging.NewNoOpLogger(),
		codeInterpreterMemoryLimit:   defaultCodeInterpreterMemoryLimit,
		codeInterpreterArtifactLimit: defaultCodeInterpreterFileLimit,
		imageUploadResolver:          newCoreOpenAIImageUploadLookup(),
	}
	for _, opt := range opts {
		opt(m)
	}
	if m.imageUploadResolver == nil {
		m.imageUploadResolver = newCoreOpenAIImageUploadLookup()
	}
	return m, nil
}

func newOpenAIHTTPClient(baseURL, resolveIP string) (*http.Client, bool, error) {
	resolveIP = strings.TrimSpace(resolveIP)
	if resolveIP == "" {
		return nil, false, nil
	}

	resolveTarget := "api.openai.com"
	if baseURL != "" {
		parsedBaseURL, err := url.Parse(baseURL)
		if err != nil {
			return nil, false, err
		}
		if host := strings.TrimSpace(parsedBaseURL.Hostname()); host != "" {
			resolveTarget = host
		}
	}

	baseTransport := http.DefaultTransport
	transport, ok := baseTransport.(*http.Transport)
	if !ok {
		return nil, false, serrors.New(serrors.Internal, "unexpected default transport type").WithOp("openai.httpclient.transport")
	}
	cloned := transport.Clone()
	dialer := &net.Dialer{
		Timeout:   30 * time.Second,
		KeepAlive: 30 * time.Second,
	}
	cloned.DialContext = func(ctx context.Context, network, addr string) (net.Conn, error) {
		host, port, err := net.SplitHostPort(addr)
		if err != nil {
			return dialer.DialContext(ctx, network, addr)
		}
		if strings.EqualFold(host, resolveTarget) {
			addr = net.JoinHostPort(resolveIP, port)
		}
		return dialer.DialContext(ctx, network, addr)
	}

	return &http.Client{
		Transport: cloned,
		Timeout:   2 * time.Minute,
	}, true, nil
}

// Generate sends a blocking request to the OpenAI Responses API.
func (m *OpenAIModel) Generate(ctx context.Context, req agents.Request, opts ...agents.GenerateOption) (*agents.Response, error) {
	const op serrors.Op = "OpenAIModel.Generate"

	config := agents.ApplyGenerateOptions(opts...)
	params := m.buildResponseParams(ctx, req, config)

	resp, err := m.client.Responses.New(ctx, params)
	if err != nil && hasPreviousResponseID(req) && isPreviousResponseNotFoundError(err) {
		recoveryReq := req
		recoveryReq.PreviousResponseID = nil
		params = m.buildResponseParams(ctx, recoveryReq, config)
		resp, err = m.client.Responses.New(ctx, params)
	}
	if err != nil {
		return nil, serrors.WrapContext(op, err, "OpenAI API request failed")
	}

	return m.mapResponse(resp)
}

// Stream sends a streaming request to the OpenAI Responses API.
func (m *OpenAIModel) Stream(ctx context.Context, req agents.Request, opts ...agents.GenerateOption) (types.Generator[agents.Chunk], error) {
	config := agents.ApplyGenerateOptions(opts...)

	return types.NewGenerator(ctx, func(genCtx context.Context, yield func(agents.Chunk) bool) error {
		params := m.buildResponseParams(genCtx, req, config)
		emitted := false
		err := m.consumeOpenAIStream(genCtx, params, yield, &emitted)
		if err == nil || emitted || !hasPreviousResponseID(req) || !isPreviousResponseNotFoundError(err) {
			return err
		}

		recoveryReq := req
		recoveryReq.PreviousResponseID = nil
		recoveryParams := m.buildResponseParams(genCtx, recoveryReq, config)
		return m.consumeOpenAIStream(genCtx, recoveryParams, yield, &emitted)
	}, types.WithBufferSize(10)), nil
}

func (m *OpenAIModel) consumeOpenAIStream(
	ctx context.Context,
	params responses.ResponseNewParams,
	yield func(agents.Chunk) bool,
	emitted *bool,
) error {
	const op serrors.Op = "OpenAIModel.consumeOpenAIStream"

	stream := m.client.Responses.NewStreaming(ctx, params)
	defer func() {
		if err := stream.Close(); err != nil {
			m.logger.Warn(ctx, "stream close error", map[string]any{
				"error": err.Error(),
				"model": m.modelName,
			})
		}
	}()

	toolCallAccum := make(map[string]*toolCallAccumEntry)
	var toolCallOrder []string

	for stream.Next() {
		event := stream.Current()

		if err := openAIStreamTerminalError(event); err != nil {
			return serrors.WrapContext(op, err, "OpenAI response stream terminated unsuccessfully")
		}

		switch event.Type {
		case "response.output_text.delta":
			*emitted = true
			if !yield(agents.Chunk{Delta: event.Delta}) {
				return nil
			}

		case "response.reasoning_summary_text.delta":
			*emitted = true
			if !yield(agents.Chunk{Thinking: event.Delta}) {
				return nil
			}

		case "response.function_call_arguments.delta":
			callID := event.ItemID
			if _, ok := toolCallAccum[callID]; !ok {
				toolCallAccum[callID] = &toolCallAccumEntry{id: callID}
				toolCallOrder = append(toolCallOrder, callID)
			}
			toolCallAccum[callID].args += event.Delta

		case "response.function_call_arguments.done":
			callID := event.ItemID
			if a, ok := toolCallAccum[callID]; ok {
				a.name = event.Name
				a.args = event.Arguments
			}

		case "response.output_item.done":
			if event.Item.Type == "function_call" {
				functionCall := event.Item.AsFunctionCall()
				itemID := functionCallItemKey(functionCall, event.ItemID)
				if itemID == "" {
					m.logger.Warn(ctx, "skipping function_call output_item.done without item id", map[string]any{
						"call_id": functionCall.CallID,
						"name":    functionCall.Name,
					})
					continue
				}
				if a, ok := toolCallAccum[itemID]; ok {
					a.callID = functionCall.CallID
					if a.name == "" {
						a.name = functionCall.Name
					}
					if a.args == "" {
						a.args = functionCall.Arguments
					}
				} else {
					toolCallAccum[itemID] = &toolCallAccumEntry{
						id:     itemID,
						callID: functionCall.CallID,
						name:   functionCall.Name,
						args:   functionCall.Arguments,
					}
					toolCallOrder = append(toolCallOrder, itemID)
				}

				readyToolCalls := m.buildReadyToolCallsFromAccum(toolCallAccum, toolCallOrder)
				if len(readyToolCalls) > 0 {
					*emitted = true
					if !yield(agents.Chunk{ToolCalls: readyToolCalls}) {
						return nil
					}
				}
			}

		case "response.completed":
			resp := event.Response
			agentResp, err := m.mapResponse(&resp)
			if err != nil {
				return serrors.WrapContext(op, err, "failed to map completed response")
			}

			toolCalls := m.buildToolCallsFromAccum(toolCallAccum, toolCallOrder)
			if len(agentResp.Message.ToolCalls()) > 0 && len(toolCalls) == 0 {
				toolCalls = agentResp.Message.ToolCalls()
			}

			chunk := agents.Chunk{
				Done:                   true,
				ToolCalls:              toolCalls,
				Usage:                  &agentResp.Usage,
				FinishReason:           agentResp.FinishReason,
				Citations:              agentResp.Message.Citations(),
				CodeInterpreterResults: agentResp.CodeInterpreterResults,
				FileAnnotations:        agentResp.FileAnnotations,
				ProviderResponseID:     agentResp.ProviderResponseID,
				Thinking:               agentResp.Thinking,
			}
			*emitted = true
			if !yield(chunk) {
				return nil
			}
			return nil
		}
	}

	if err := stream.Err(); err != nil {
		return serrors.WrapContext(op, err, "stream error")
	}

	return nil
}

func hasPreviousResponseID(req agents.Request) bool {
	return req.PreviousResponseID != nil && strings.TrimSpace(*req.PreviousResponseID) != ""
}

func isPreviousResponseNotFoundError(err error) bool {
	var apiErr *openai.Error
	if errors.As(err, &apiErr) {
		return apiErr.Code == "previous_response_not_found" &&
			apiErr.Param == "previous_response_id"
	}

	// Some streaming transports preserve the provider payload only in the
	// wrapped error text. Keep this fallback deliberately narrow: both the
	// exact provider code and the exact parameter must be present.
	raw := err.Error()
	return strings.Contains(raw, "previous_response_not_found") &&
		strings.Contains(raw, "previous_response_id")
}

type openAIStreamError struct {
	Type       string `json:"type"`
	Code       string `json:"code"`
	Message    string `json:"message"`
	ResponseID string `json:"response_id,omitempty"`
	Reason     string `json:"reason,omitempty"`
}

func (e *openAIStreamError) Error() string {
	payload, err := json.Marshal(e)
	if err != nil {
		return e.Message
	}
	return string(payload)
}

func openAIStreamTerminalError(event responses.ResponseStreamEventUnion) error {
	switch event.Type {
	case "response.failed":
		code := strings.TrimSpace(string(event.Response.Error.Code))
		if code == "" {
			code = "response_failed"
		}
		message := strings.TrimSpace(event.Response.Error.Message)
		if message == "" {
			message = "OpenAI failed to generate a response"
		}
		return &openAIStreamError{
			Type:       "response_failed",
			Code:       code,
			Message:    message,
			ResponseID: event.Response.ID,
		}
	case "response.incomplete":
		reason := strings.TrimSpace(event.Response.IncompleteDetails.Reason)
		if reason == "" {
			reason = "unknown"
		}
		return &openAIStreamError{
			Type:       "response_incomplete",
			Code:       "response_incomplete",
			Message:    "OpenAI response was incomplete: " + reason,
			ResponseID: event.Response.ID,
			Reason:     reason,
		}
	default:
		return nil
	}
}

func normalizeCodeInterpreterMemoryLimit(limit string) (string, bool) {
	normalized := strings.ToLower(strings.TrimSpace(limit))
	switch normalized {
	case "1g", "4g", "16g", "64g":
		return normalized, true
	default:
		return "", false
	}
}

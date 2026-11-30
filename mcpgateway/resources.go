package mcpgateway

import (
	"context"
	"errors"
	"net/url"
	"strings"

	"github.com/google/uuid"
	sdk "github.com/modelcontextprotocol/go-sdk/mcp"

	"github.com/iota-uz/iota-sdk/pkg/mcp"
	"github.com/iota-uz/iota-sdk/pkg/serrors"
)

const (
	ResourceGlossaryURI  = "app://glossary"
	ResourceHelpTemplate = "app://help/{topic}"
	ResourceGuideTmpl    = "app://guides/{id}"
	ResourceEntityTmpl   = "app://entities/{kind}/{id}"
	ResourceArtifactTmpl = "app://artifacts/{id}"
)

// ResourceContent is the payload returned by a ResourceProvider.
type ResourceContent struct {
	MIMEType string
	Text     string
	Blob     []byte
}

// ResourceProvider serves VM-free read-only MCP resources backed by the
// application's shared help, guides, glossary, entities, and artifacts.
type ResourceProvider interface {
	Help(ctx context.Context, topic string) (*ResourceContent, error)
	Guide(ctx context.Context, id string) (*ResourceContent, error)
	Glossary(ctx context.Context) (*ResourceContent, error)
	Entity(ctx context.Context, kind, id string) (*ResourceContent, error)
	Artifact(ctx context.Context, id string) (*ResourceContent, error)
}

// ResourceProviderFuncs adapts optional callback functions into a ResourceProvider.
// Any nil callback resolves to sdk.ResourceNotFoundError.
type ResourceProviderFuncs struct {
	HelpFunc     func(ctx context.Context, topic string) (*ResourceContent, error)
	GuideFunc    func(ctx context.Context, id string) (*ResourceContent, error)
	GlossaryFunc func(ctx context.Context) (*ResourceContent, error)
	EntityFunc   func(ctx context.Context, kind, id string) (*ResourceContent, error)
	ArtifactFunc func(ctx context.Context, id string) (*ResourceContent, error)
}

func (f ResourceProviderFuncs) Help(ctx context.Context, topic string) (*ResourceContent, error) {
	if f.HelpFunc == nil {
		return nil, serrors.New(serrors.NotFound, "help resource not available")
	}
	return f.HelpFunc(ctx, topic)
}

func (f ResourceProviderFuncs) Guide(ctx context.Context, id string) (*ResourceContent, error) {
	if f.GuideFunc == nil {
		return nil, serrors.New(serrors.NotFound, "guide resource not available")
	}
	return f.GuideFunc(ctx, id)
}

func (f ResourceProviderFuncs) Glossary(ctx context.Context) (*ResourceContent, error) {
	if f.GlossaryFunc == nil {
		return nil, serrors.New(serrors.NotFound, "glossary resource not available")
	}
	return f.GlossaryFunc(ctx)
}

func (f ResourceProviderFuncs) Entity(ctx context.Context, kind, id string) (*ResourceContent, error) {
	if f.EntityFunc == nil {
		return nil, serrors.New(serrors.NotFound, "entity resource not available")
	}
	return f.EntityFunc(ctx, kind, id)
}

func (f ResourceProviderFuncs) Artifact(ctx context.Context, id string) (*ResourceContent, error) {
	if f.ArtifactFunc == nil {
		return nil, serrors.New(serrors.NotFound, "artifact resource not available")
	}
	return f.ArtifactFunc(ctx, id)
}

// RegisterResources registers the standard VM-free MCP resources and templates:
//   - app://glossary
//   - app://help/{topic}
//   - app://guides/{id}
//   - app://entities/{kind}/{id}
//   - app://artifacts/{id}
func RegisterResources(server *sdk.Server, provider ResourceProvider) {
	if server == nil || provider == nil {
		return
	}

	server.AddResource(&sdk.Resource{
		URI:         ResourceGlossaryURI,
		Name:        "glossary",
		Title:       "Localized Glossary",
		Description: "Localized terminology mapping between machine IDs, UI labels, navigation paths, aliases, and enums.",
		MIMEType:    "application/json",
	}, func(ctx context.Context, req *sdk.ReadResourceRequest) (*sdk.ReadResourceResult, error) {
		ctx = resourceContext(ctx, req)
		content, err := provider.Glossary(ctx)
		return wrapResourceResult(req.Params.URI, content, err)
	})

	server.AddResourceTemplate(&sdk.ResourceTemplate{
		URITemplate: ResourceHelpTemplate,
		Name:        "help",
		Title:       "Help Topic",
		Description: "Progressive help card for a catalog, module, tool, entity.op, or search topic.",
		MIMEType:    "application/json",
	}, func(ctx context.Context, req *sdk.ReadResourceRequest) (*sdk.ReadResourceResult, error) {
		topic, ok := parseSingleSegment(req.Params.URI, "app://help/")
		if !ok {
			return nil, sdk.ResourceNotFoundError(req.Params.URI)
		}
		ctx = resourceContext(ctx, req)
		content, err := provider.Help(ctx, topic)
		return wrapResourceResult(req.Params.URI, content, err)
	})

	server.AddResourceTemplate(&sdk.ResourceTemplate{
		URITemplate: ResourceGuideTmpl,
		Name:        "guides",
		Title:       "Workflow Guide",
		Description: "Domain and workflow guide document by ID.",
		MIMEType:    "text/markdown",
	}, func(ctx context.Context, req *sdk.ReadResourceRequest) (*sdk.ReadResourceResult, error) {
		id, ok := parseSingleSegment(req.Params.URI, "app://guides/")
		if !ok {
			return nil, sdk.ResourceNotFoundError(req.Params.URI)
		}
		ctx = resourceContext(ctx, req)
		content, err := provider.Guide(ctx, id)
		return wrapResourceResult(req.Params.URI, content, err)
	})

	server.AddResourceTemplate(&sdk.ResourceTemplate{
		URITemplate: ResourceEntityTmpl,
		Name:        "entities",
		Title:       "Entity Snapshot",
		Description: "Read-only entity record by kind and ID.",
		MIMEType:    "application/json",
	}, func(ctx context.Context, req *sdk.ReadResourceRequest) (*sdk.ReadResourceResult, error) {
		kind, id, ok := parseTwoSegments(req.Params.URI, "app://entities/")
		if !ok {
			return nil, sdk.ResourceNotFoundError(req.Params.URI)
		}
		ctx = resourceContext(ctx, req)
		content, err := provider.Entity(ctx, kind, id)
		return wrapResourceResult(req.Params.URI, content, err)
	})

	server.AddResourceTemplate(&sdk.ResourceTemplate{
		URITemplate: ResourceArtifactTmpl,
		Name:        "artifacts",
		Title:       "Artifact",
		Description: "Generated artifact content by ID.",
	}, func(ctx context.Context, req *sdk.ReadResourceRequest) (*sdk.ReadResourceResult, error) {
		id, ok := parseSingleSegment(req.Params.URI, "app://artifacts/")
		if !ok {
			return nil, sdk.ResourceNotFoundError(req.Params.URI)
		}
		ctx = resourceContext(ctx, req)
		content, err := provider.Artifact(ctx, id)
		return wrapResourceResult(req.Params.URI, content, err)
	})
}

func resourceContext(ctx context.Context, req *sdk.ReadResourceRequest) context.Context {
	if req != nil && req.Extra != nil && req.Extra.TokenInfo != nil {
		if p, ok := req.Extra.TokenInfo.Extra[principalKey].(mcp.Principal); ok {
			ctx = mcp.WithPrincipal(ctx, p)
		}
	}
	return mcp.WithRequestID(ctx, uuid.NewString())
}

func wrapResourceResult(uri string, content *ResourceContent, err error) (*sdk.ReadResourceResult, error) {
	if err != nil {
		if isNotFoundErr(err) {
			return nil, sdk.ResourceNotFoundError(uri)
		}
		return nil, err
	}
	if content == nil {
		return nil, sdk.ResourceNotFoundError(uri)
	}
	mime := content.MIMEType
	if mime == "" && len(content.Blob) == 0 {
		mime = "application/json"
	}
	return &sdk.ReadResourceResult{
		Contents: []*sdk.ResourceContents{{
			URI:      uri,
			MIMEType: mime,
			Text:     content.Text,
			Blob:     content.Blob,
		}},
	}, nil
}

func isNotFoundErr(err error) bool {
	if serrors.CodeOf(err) == serrors.NotFound {
		return true
	}
	var f *mcp.Failure
	if errors.As(err, &f) && f.Code == mcp.CodeNotFound {
		return true
	}
	return false
}

func parseSingleSegment(uri, prefix string) (string, bool) {
	rest, ok := strings.CutPrefix(uri, prefix)
	if !ok || rest == "" || strings.Contains(rest, "/") {
		return "", false
	}
	val, err := url.PathUnescape(rest)
	if err != nil || val == "" {
		return "", false
	}
	return val, true
}

func parseTwoSegments(uri, prefix string) (string, string, bool) {
	rest, ok := strings.CutPrefix(uri, prefix)
	if !ok || rest == "" {
		return "", "", false
	}
	parts := strings.Split(rest, "/")
	if len(parts) != 2 || parts[0] == "" || parts[1] == "" {
		return "", "", false
	}
	a, errA := url.PathUnescape(parts[0])
	b, errB := url.PathUnescape(parts[1])
	if errA != nil || errB != nil || a == "" || b == "" {
		return "", "", false
	}
	return a, b, true
}

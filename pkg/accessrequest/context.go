package accessrequest

import (
	"context"
	"net/http"
	"sync"
)

type handlerKey struct{}
type cacheKey struct{}
type deniedKey struct{}
type nextKey struct{}

type stateCache struct {
	mu     sync.Mutex
	states map[Target]State
}

// WithHandler returns ctx carrying h and a fresh per-request state cache.
// A nil h leaves the SDK without an integration.
func WithHandler(ctx context.Context, h Handler) context.Context {
	if h == nil {
		return ctx
	}
	ctx = context.WithValue(ctx, handlerKey{}, h)
	return context.WithValue(ctx, cacheKey{}, &stateCache{states: map[Target]State{}})
}

// HandlerFrom returns the Handler of ctx.
func HandlerFrom(ctx context.Context) (Handler, bool) {
	h, ok := ctx.Value(handlerKey{}).(Handler)
	return h, ok && h != nil
}

// Enabled reports whether the host installed a Handler for this request.
func Enabled(ctx context.Context) bool {
	_, ok := HandlerFrom(ctx)
	return ok
}

// Middleware installs h on every request. Hosts that do not use the
// composition container install it themselves; the core component installs
// it for a Handler provided in the container.
func Middleware(h Handler) func(http.Handler) http.Handler {
	return func(next http.Handler) http.Handler {
		if h == nil {
			return next
		}
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			next.ServeHTTP(w, r.WithContext(WithHandler(r.Context(), h)))
		})
	}
}

// Lookup returns the user's State for target, asking the Handler at most once
// per request and Target. Without a Handler it returns the zero State, which
// is not Visible.
func Lookup(ctx context.Context, target Target) (State, error) {
	states, err := LookupMany(ctx, []Target{target})
	if err != nil {
		return State{}, err
	}
	return states[0], nil
}

// LookupMany is Lookup for several Targets, using BatchHandler when the
// Handler implements it.
func LookupMany(ctx context.Context, targets []Target) ([]State, error) {
	result := make([]State, len(targets))
	h, ok := HandlerFrom(ctx)
	if !ok || len(targets) == 0 {
		return result, nil
	}
	cache, _ := ctx.Value(cacheKey{}).(*stateCache)
	missing := make([]Target, 0, len(targets))
	missingAt := map[Target][]int{}
	for i, target := range targets {
		if target.Validate() != nil {
			continue
		}
		if cache != nil {
			cache.mu.Lock()
			state, hit := cache.states[target]
			cache.mu.Unlock()
			if hit {
				result[i] = state
				continue
			}
		}
		if _, seen := missingAt[target]; !seen {
			missing = append(missing, target)
		}
		missingAt[target] = append(missingAt[target], i)
	}
	if len(missing) == 0 {
		return result, nil
	}
	states, err := fetch(ctx, h, missing)
	if err != nil {
		return make([]State, len(targets)), err
	}
	for j, state := range states {
		for _, i := range missingAt[missing[j]] {
			result[i] = state
		}
		if cache != nil {
			cache.mu.Lock()
			cache.states[missing[j]] = state
			cache.mu.Unlock()
		}
	}
	return result, nil
}

func fetch(ctx context.Context, h Handler, targets []Target) ([]State, error) {
	if batch, ok := h.(BatchHandler); ok && len(targets) > 1 {
		states, err := batch.States(ctx, targets)
		if err != nil {
			return nil, err
		}
		if len(states) != len(targets) {
			return nil, errBatchLength
		}
		return states, nil
	}
	states := make([]State, len(targets))
	for i, target := range targets {
		state, err := h.State(ctx, target)
		if err != nil {
			return nil, err
		}
		states[i] = state
	}
	return states, nil
}

// Remember stores state as the current State of target for the rest of the
// request, so controls rendered after a submission agree with it.
func Remember(ctx context.Context, target Target, state State) {
	if cache, ok := ctx.Value(cacheKey{}).(*stateCache); ok {
		cache.mu.Lock()
		cache.states[target] = state
		cache.mu.Unlock()
	}
}

// RememberFailed keeps the zero State for the rest of the request for those
// of targets that have no State cached yet: the answer to a Handler error.
// States already cached (by an earlier lookup or Remember) are kept, so a
// failure on one Target never hides another the request already showed. It
// returns the State the request now holds for each of targets, in order, so
// a choice made after the failure reads the same States as every later
// lookup in the request. The next request asks the Handler again.
func RememberFailed(ctx context.Context, targets ...Target) []State {
	states := make([]State, len(targets))
	cache, ok := ctx.Value(cacheKey{}).(*stateCache)
	if !ok {
		return states
	}
	cache.mu.Lock()
	defer cache.mu.Unlock()
	for i, target := range targets {
		if target.Validate() != nil {
			continue
		}
		state, cached := cache.states[target]
		if !cached {
			cache.states[target] = State{}
		}
		states[i] = state
	}
	return states
}

// WithDenied returns ctx naming the Target a 403 response denies; the SDK
// 403 screen offers the request control for it.
func WithDenied(ctx context.Context, target Target) context.Context {
	if target.Validate() != nil {
		return ctx
	}
	return context.WithValue(ctx, deniedKey{}, target)
}

// WithNext returns ctx carrying the local path a request control returns to
// once its request is approved; a path LocalPath refuses is ignored.
func WithNext(ctx context.Context, raw string) context.Context {
	path, ok := LocalPath(raw)
	if !ok {
		return ctx
	}
	return context.WithValue(ctx, nextKey{}, path)
}

// NextFrom returns the path set by WithNext.
func NextFrom(ctx context.Context) string {
	path, _ := ctx.Value(nextKey{}).(string)
	return path
}

// DeniedFrom returns the Target set by WithDenied.
func DeniedFrom(ctx context.Context) (Target, bool) {
	target, ok := ctx.Value(deniedKey{}).(Target)
	return target, ok
}

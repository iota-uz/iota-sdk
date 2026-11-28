package serve

import (
	"container/list"
	"context"
	"fmt"
	"sync"
	"time"

	"github.com/iota-uz/iota-sdk/pkg/lens/document"
	"github.com/iota-uz/iota-sdk/pkg/lens/resource"
)

type cubeCacheEntry struct {
	key         string
	value       ResolvedCube
	expiresAt   time.Time
	gen         uint64
	reservation *resource.Reservation
	element     *list.Element
}

type cubeFlight struct {
	done      chan struct{}
	cancel    context.CancelFunc
	waiters   int
	abandoned bool
	value     ResolvedCube
	err       error
}

// hostCubeCache memoizes resolved cubes (and lazily loaded CubeSpecs) with
// bounded LRU capacity, byte-budget accounting, TTL expiry, and singleflight
// coalescing keyed by canonical ReportKey (DataScope, Namespace, Version,
// Locale, Timezone, Variant, Params).
type hostCubeCache struct {
	mu            sync.Mutex
	ttl           time.Duration
	maxEntries    int
	maxEntryBytes int64
	buildTimeout  time.Duration
	budget        *resource.Budget
	limiter       *ReportBuildLimiter
	byKey         map[string]*cubeCacheEntry
	// flights tracks already-admitted in-flight loads (joinable by both
	// ReportCache builders and facet-options callers without deadlocking on
	// BuildLimiter).
	flights map[string]*cubeFlight
	// pendingAdmit tracks facet-options flights currently acquiring BuildLimiter
	// admission so duplicate same-key facet misses coalesce before competing for
	// limiter slots, while already-admitted document builds never wait on them.
	pendingAdmit map[string]*cubeFlight
	latestGen    map[string]uint64
	nextGen      uint64
	lru          *list.List
	closed       bool
	closeCh      chan struct{}
}

func newHostCubeCache(
	ttl time.Duration,
	maxEntries int,
	maxEntryBytes int64,
	buildTimeout time.Duration,
	budget *resource.Budget,
	limiter *ReportBuildLimiter,
) *hostCubeCache {
	if ttl <= 0 {
		ttl = defaultHostTTL
	}
	if maxEntries <= 0 {
		maxEntries = defaultHostMaxEntries
	}
	if maxEntryBytes <= 0 {
		maxEntryBytes = document.DefaultMaxDocumentBytes
	}
	if buildTimeout <= 0 {
		buildTimeout = defaultWorkTimeout
	}
	return &hostCubeCache{
		ttl:           ttl,
		maxEntries:    maxEntries,
		maxEntryBytes: maxEntryBytes,
		buildTimeout:  buildTimeout,
		budget:        budget,
		limiter:       limiter,
		byKey:         make(map[string]*cubeCacheEntry),
		flights:       make(map[string]*cubeFlight),
		pendingAdmit:  make(map[string]*cubeFlight),
		latestGen:     make(map[string]uint64),
		lru:           list.New(),
		closeCh:       make(chan struct{}),
	}
}

func (c *hostCubeCache) getOrLoad(
	ctx context.Context,
	key ReportKey,
	admit bool,
	load func(context.Context) (ResolvedCube, error),
) (ResolvedCube, error) {
	canonical, err := key.canonical()
	if err != nil {
		return ResolvedCube{}, err
	}
	if RecomputeRequested(ctx) {
		return c.loadDirect(ctx, canonical, admit, load)
	}

	c.mu.Lock()
	if c.closed {
		c.mu.Unlock()
		return ResolvedCube{}, context.Canceled
	}
	if val, hit := c.lookupLocked(canonical); hit {
		c.mu.Unlock()
		return val, nil
	}
	if flight := c.flights[canonical]; flight != nil && !flight.abandoned {
		flight.waiters++
		c.mu.Unlock()
		return c.waitFlight(ctx, canonical, flight)
	}
	if admit && c.limiter != nil {
		// Coalesce duplicate same-key facet misses before calling BuildLimiter.Acquire
		// so concurrent identical facet requests never fail with spurious 503 busy errors.
		if flight := c.pendingAdmit[canonical]; flight != nil && !flight.abandoned {
			flight.waiters++
			c.mu.Unlock()
			return c.waitFlight(ctx, canonical, flight)
		}
		workCtx, cancel := context.WithTimeout(context.WithoutCancel(ctx), c.buildTimeout)
		flight := &cubeFlight{
			done:    make(chan struct{}),
			cancel:  cancel,
			waiters: 1,
		}
		c.pendingAdmit[canonical] = flight
		c.mu.Unlock()
		go c.runPendingAdmitFlight(workCtx, canonical, flight, load)
		return c.waitFlight(ctx, canonical, flight)
	}

	// Already admitted (or no limiter configured): publish immediately into flights.
	workCtx, cancel := context.WithTimeout(context.WithoutCancel(ctx), c.buildTimeout)
	flight := &cubeFlight{
		done:    make(chan struct{}),
		cancel:  cancel,
		waiters: 1,
	}
	c.flights[canonical] = flight
	c.nextGen++
	gen := c.nextGen
	c.mu.Unlock()

	go c.executeFlight(workCtx, canonical, flight, gen, nil, load)
	return c.waitFlight(ctx, canonical, flight)
}

func (c *hostCubeCache) runPendingAdmitFlight(
	workCtx context.Context,
	canonical string,
	flight *cubeFlight,
	load func(context.Context) (ResolvedCube, error),
) {
	admitCtx, stopClose := c.contextWithClose(workCtx)
	release, err := c.limiter.Acquire(admitCtx)
	stopClose()
	if err != nil {
		c.mu.Lock()
		if c.pendingAdmit[canonical] == flight {
			delete(c.pendingAdmit, canonical)
		}
		flight.err = err
		close(flight.done)
		c.mu.Unlock()
		flight.cancel()
		return
	}

	c.mu.Lock()
	if c.closed || flight.abandoned {
		if c.pendingAdmit[canonical] == flight {
			delete(c.pendingAdmit, canonical)
		}
		flight.err = context.Canceled
		close(flight.done)
		c.mu.Unlock()
		release()
		flight.cancel()
		return
	}
	if val, hit := c.lookupLocked(canonical); hit {
		if c.pendingAdmit[canonical] == flight {
			delete(c.pendingAdmit, canonical)
		}
		flight.value = val
		close(flight.done)
		c.mu.Unlock()
		release()
		flight.cancel()
		return
	}
	if existing := c.flights[canonical]; existing != nil && !existing.abandoned {
		// An already-admitted load (e.g. from ReportCache.Materialize) is already
		// running for this key; release our permit and forward its result.
		existing.waiters++
		if c.pendingAdmit[canonical] == flight {
			delete(c.pendingAdmit, canonical)
		}
		c.mu.Unlock()
		release()
		val, waitErr := c.waitFlight(workCtx, canonical, existing)
		c.mu.Lock()
		flight.value = val
		flight.err = waitErr
		close(flight.done)
		c.mu.Unlock()
		flight.cancel()
		return
	}

	if c.pendingAdmit[canonical] == flight {
		delete(c.pendingAdmit, canonical)
	}
	c.flights[canonical] = flight
	c.nextGen++
	gen := c.nextGen
	c.mu.Unlock()

	c.executeFlight(workCtx, canonical, flight, gen, release, load)
}

func (c *hostCubeCache) executeFlight(
	workCtx context.Context,
	canonical string,
	flight *cubeFlight,
	gen uint64,
	release func(),
	load func(context.Context) (ResolvedCube, error),
) {
	var (
		val ResolvedCube
		err error
	)
	defer func() {
		if recovered := recover(); recovered != nil {
			val = ResolvedCube{}
			err = fmt.Errorf("cube resolver panicked: %v", recovered)
		}
		if release != nil {
			release()
		}
		c.mu.Lock()
		if err == nil && workCtx.Err() != nil {
			err = workCtx.Err()
		}
		if err == nil && !c.closed && !flight.abandoned {
			c.storeLocked(canonical, val, gen)
		}
		flight.value = val
		flight.err = err
		if c.flights[canonical] == flight {
			delete(c.flights, canonical)
		}
		c.pruneGenLocked(canonical)
		close(flight.done)
		c.mu.Unlock()
		flight.cancel()
	}()
	val, err = load(workCtx)
}

func (c *hostCubeCache) loadDirect(
	ctx context.Context,
	canonical string,
	admit bool,
	load func(context.Context) (ResolvedCube, error),
) (ResolvedCube, error) {
	c.mu.Lock()
	closed := c.closed
	c.mu.Unlock()
	if closed {
		return ResolvedCube{}, context.Canceled
	}
	if admit && c.limiter != nil {
		admitCtx, stopClose := c.contextWithClose(ctx)
		release, err := c.limiter.Acquire(admitCtx)
		stopClose()
		if err != nil {
			return ResolvedCube{}, err
		}
		defer release()
		c.mu.Lock()
		closed = c.closed
		c.mu.Unlock()
		if closed {
			return ResolvedCube{}, context.Canceled
		}
	}
	c.mu.Lock()
	c.nextGen++
	gen := c.nextGen
	c.mu.Unlock()

	val, err := load(ctx)
	if err != nil {
		return ResolvedCube{}, err
	}
	if ctx.Err() != nil {
		return ResolvedCube{}, ctx.Err()
	}
	c.mu.Lock()
	if !c.closed {
		c.storeLocked(canonical, val, gen)
	}
	c.mu.Unlock()
	return val, nil
}

func (c *hostCubeCache) contextWithClose(parent context.Context) (context.Context, func()) {
	ctx, cancel := context.WithCancel(parent)
	done := make(chan struct{})
	go func() {
		select {
		case <-c.closeCh:
			cancel()
		case <-done:
		}
	}()
	return ctx, func() {
		close(done)
		cancel()
	}
}

func (c *hostCubeCache) lookupLocked(canonical string) (ResolvedCube, bool) {
	entry := c.byKey[canonical]
	if entry == nil {
		return ResolvedCube{}, false
	}
	if !time.Now().Before(entry.expiresAt) {
		c.removeLocked(entry)
		return ResolvedCube{}, false
	}
	c.lru.MoveToFront(entry.element)
	return entry.value, true
}

func (c *hostCubeCache) waitFlight(ctx context.Context, canonical string, flight *cubeFlight) (ResolvedCube, error) {
	defer func() {
		var cancel context.CancelFunc
		c.mu.Lock()
		flight.waiters--
		if flight.waiters == 0 {
			flight.abandoned = true
			if c.flights[canonical] == flight {
				delete(c.flights, canonical)
			}
			if c.pendingAdmit[canonical] == flight {
				delete(c.pendingAdmit, canonical)
			}
			c.pruneGenLocked(canonical)
			cancel = flight.cancel
		}
		c.mu.Unlock()
		if cancel != nil {
			cancel()
		}
	}()
	select {
	case <-ctx.Done():
		return ResolvedCube{}, ctx.Err()
	case <-flight.done:
		if flight.err != nil {
			return ResolvedCube{}, flight.err
		}
		return flight.value, nil
	}
}

func (c *hostCubeCache) storeLocked(canonical string, val ResolvedCube, gen uint64) {
	if gen < c.latestGen[canonical] {
		return
	}
	c.latestGen[canonical] = gen

	existing := c.byKey[canonical]
	var res *resource.Reservation
	if c.budget != nil {
		bytes, cacheable := estimateCubeEntryBytes(canonical, val, c.maxEntryBytes)
		if !cacheable {
			if existing != nil {
				c.removeLocked(existing)
			}
			c.pruneGenLocked(canonical)
			return
		}
		if existing != nil && existing.reservation != nil {
			if replaced, err := c.budget.Replace(existing.reservation, bytes); err == nil {
				existing.value = val
				existing.expiresAt = time.Now().Add(c.ttl)
				existing.gen = gen
				existing.reservation = replaced
				c.lru.MoveToFront(existing.element)
				return
			}
			c.removeLocked(existing)
			existing = nil
		}
		for {
			reserved, err := c.budget.Reserve(bytes)
			if err == nil {
				res = reserved
				break
			}
			back := c.lru.Back()
			if back == nil {
				// Entry cannot fit in the shared budget even when this cache is empty;
				// serve the value for the current request without caching it.
				c.pruneGenLocked(canonical)
				return
			}
			c.removeLocked(back.Value.(*cubeCacheEntry))
		}
	}

	now := time.Now()
	if existing != nil {
		existing.value = val
		existing.expiresAt = now.Add(c.ttl)
		existing.gen = gen
		if res != nil {
			if existing.reservation != nil {
				existing.reservation.Release()
			}
			existing.reservation = res
		}
		c.lru.MoveToFront(existing.element)
		return
	}
	entry := &cubeCacheEntry{
		key:         canonical,
		value:       val,
		expiresAt:   now.Add(c.ttl),
		gen:         gen,
		reservation: res,
	}
	entry.element = c.lru.PushFront(entry)
	c.byKey[canonical] = entry
	for c.lru.Len() > c.maxEntries {
		back := c.lru.Back()
		if back == nil {
			break
		}
		c.removeLocked(back.Value.(*cubeCacheEntry))
	}
}

func (c *hostCubeCache) removeLocked(entry *cubeCacheEntry) {
	if entry == nil {
		return
	}
	if entry.element != nil {
		c.lru.Remove(entry.element)
		entry.element = nil
	}
	if c.byKey[entry.key] == entry {
		delete(c.byKey, entry.key)
	}
	if entry.reservation != nil {
		entry.reservation.Release()
		entry.reservation = nil
	}
	c.pruneGenLocked(entry.key)
}

func (c *hostCubeCache) pruneGenLocked(canonical string) {
	if c.byKey[canonical] == nil && c.flights[canonical] == nil && c.pendingAdmit[canonical] == nil {
		delete(c.latestGen, canonical)
	}
}

func estimateCubeEntryBytes(canonical string, val ResolvedCube, limit int64) (int64, bool) {
	if limit <= 0 {
		limit = document.DefaultMaxDocumentBytes
	}
	size := int64(len(canonical)) + 1024 +
		int64(len(val.Spec.Dimensions)+len(val.Spec.Measures)+len(val.Spec.Joins)+len(val.Spec.Where))*256
	if size > limit {
		return 0, false
	}
	if val.Spec.Data != nil {
		dataBytes, err := resource.Estimate(val.Spec.Data, limit-size)
		if err != nil {
			return 0, false
		}
		size += dataBytes
	}
	for _, dim := range val.Spec.Dimensions {
		if dim.Override != nil && dim.Override.Static != nil {
			overrideBytes, err := resource.Estimate(dim.Override.Static, limit-size)
			if err != nil {
				return 0, false
			}
			size += overrideBytes
		}
	}
	for _, measure := range val.Spec.Measures {
		if measure.Override != nil && measure.Override.Static != nil {
			overrideBytes, err := resource.Estimate(measure.Override.Static, limit-size)
			if err != nil {
				return 0, false
			}
			size += overrideBytes
		}
	}
	if size > limit {
		return 0, false
	}
	return size, true
}

func (c *hostCubeCache) Close() {
	c.mu.Lock()
	if !c.closed {
		c.closed = true
		close(c.closeCh)
	}
	cancels := make([]context.CancelFunc, 0, len(c.flights)+len(c.pendingAdmit))
	for _, flight := range c.flights {
		cancels = append(cancels, flight.cancel)
	}
	for _, flight := range c.pendingAdmit {
		cancels = append(cancels, flight.cancel)
	}
	for _, entry := range c.byKey {
		if entry.reservation != nil {
			entry.reservation.Release()
			entry.reservation = nil
		}
	}
	clear(c.byKey)
	clear(c.latestGen)
	c.lru.Init()
	c.mu.Unlock()
	for _, cancel := range cancels {
		cancel()
	}
}

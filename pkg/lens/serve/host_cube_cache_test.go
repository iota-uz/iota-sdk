package serve

import (
	"context"
	"errors"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/stretchr/testify/require"

	"github.com/iota-uz/iota-sdk/pkg/lens/cube"
	"github.com/iota-uz/iota-sdk/pkg/lens/frame"
	"github.com/iota-uz/iota-sdk/pkg/lens/resource"
)

func cubeTestKey(params string) ReportKey {
	return ReportKey{
		Namespace: "/test/lens",
		DataScope: "tenant-1",
		Version:   "v1",
		Locale:    "en",
		Timezone:  "UTC",
		Params:    params,
	}
}

func smallTestResolvedCube(t *testing.T, label string) ResolvedCube {
	t.Helper()
	fs, err := frame.FromRows("facts", frame.Row{"k": label, "v": 1.0})
	require.NoError(t, err)
	return ResolvedCube{
		Spec: cube.New("c", label).Dataset(fs).Build(),
	}
}

// Falsely green if a panic in a cube worker crashes the test process, leaks a
// BuildLimiter slot, or leaves the key unretryable.
func TestHostCubeCache_PanicContainmentAndRetry(t *testing.T) {
	t.Parallel()

	limiter := NewReportBuildLimiter(1, 0)
	cache := newHostCubeCache(time.Minute, 8, 1<<20, 5*time.Second, resource.NewBudget(4<<20), limiter)
	defer cache.Close()

	key := cubeTestKey("panic-case")
	okVal := smallTestResolvedCube(t, "recovered")

	_, err := cache.getOrLoad(context.Background(), key, true, func(context.Context) (ResolvedCube, error) {
		panic("boom in resolver")
	})
	require.ErrorContains(t, err, "boom in resolver")

	// Next request must be able to acquire the released limiter slot and succeed.
	got, err := cache.getOrLoad(context.Background(), key, true, func(context.Context) (ResolvedCube, error) {
		return okVal, nil
	})
	require.NoError(t, err)
	require.Equal(t, "recovered", got.Spec.Title)
}

// Falsely green if a new request joins a flight abandoned by its last waiter,
// or if the old abandoned worker deletes the replacement flight.
func TestHostCubeCache_AbandonedFlightNotJoinable(t *testing.T) {
	t.Parallel()

	cache := newHostCubeCache(time.Minute, 8, 1<<20, 5*time.Second, resource.NewBudget(4<<20), NewReportBuildLimiter(4, 0))
	defer cache.Close()

	key := cubeTestKey("abandon-case")
	firstStarted := make(chan struct{})
	firstRelease := make(chan struct{})
	replacementVal := smallTestResolvedCube(t, "fresh")

	ctx1, cancel1 := context.WithCancel(context.Background())
	errCh := make(chan error, 1)
	go func() {
		_, err := cache.getOrLoad(ctx1, key, true, func(loadCtx context.Context) (ResolvedCube, error) {
			close(firstStarted)
			<-firstRelease
			return ResolvedCube{}, loadCtx.Err()
		})
		errCh <- err
	}()

	<-firstStarted
	cancel1()
	require.ErrorIs(t, <-errCh, context.Canceled)

	// Old worker is still blocked on firstRelease; a live request must start a fresh flight.
	got, err := cache.getOrLoad(context.Background(), key, true, func(context.Context) (ResolvedCube, error) {
		return replacementVal, nil
	})
	require.NoError(t, err)
	require.Equal(t, "fresh", got.Spec.Title)

	// Unblock the abandoned worker; it must not clobber the cached replacement.
	close(firstRelease)
	hit, err := cache.getOrLoad(context.Background(), key, true, func(context.Context) (ResolvedCube, error) {
		return ResolvedCube{}, errors.New("expected cache hit from replacement flight")
	})
	require.NoError(t, err)
	require.Equal(t, "fresh", hit.Spec.Title)
}

// Falsely green if retained cube bytes are not reserved, evicted on pressure,
// released on Close, or skipped when oversized.
func TestHostCubeCache_ByteBudgetAccountingAndOversizedSkip(t *testing.T) {
	t.Parallel()

	budget := resource.NewBudget(16 << 10)
	cache := newHostCubeCache(time.Minute, 16, 8<<10, 5*time.Second, budget, nil)

	// 1. Normal cube is cached and accounted against budget.
	v1 := smallTestResolvedCube(t, "v1")
	got1, err := cache.getOrLoad(context.Background(), cubeTestKey("k1"), false, func(context.Context) (ResolvedCube, error) {
		return v1, nil
	})
	require.NoError(t, err)
	require.Equal(t, "v1", got1.Spec.Title)
	require.Positive(t, budget.Used(), "cached cube must reserve bytes in shared budget")

	// 2. Oversized cube (> maxEntryBytes) is served without caching.
	bigPayload := strings.Repeat("x", 4096) // ~24 KiB estimated > 8 KiB maxEntryBytes
	bigFS, err := frame.FromRows("big", frame.Row{"payload": bigPayload})
	require.NoError(t, err)
	bigVal := ResolvedCube{Spec: cube.New("big", "oversized").Dataset(bigFS).Build()}

	var bigLoads atomic.Int32
	for range 2 {
		gotBig, bigErr := cache.getOrLoad(context.Background(), cubeTestKey("k-big"), false, func(context.Context) (ResolvedCube, error) {
			bigLoads.Add(1)
			return bigVal, nil
		})
		require.NoError(t, bigErr)
		require.Equal(t, "oversized", gotBig.Spec.Title)
	}
	require.Equal(t, int32(2), bigLoads.Load(), "oversized cube must be served without caching")

	// 3. Close releases every retained byte reservation back to the shared budget.
	cache.Close()
	require.Zero(t, budget.Used(), "Close must release all cube cache budget reservations")
}

// Falsely green if a slower earlier load overwrites a fresher recompute entry.
func TestHostCubeCache_GenerationPreventsStaleOverwrite(t *testing.T) {
	t.Parallel()

	cache := newHostCubeCache(time.Minute, 8, 1<<20, 5*time.Second, resource.NewBudget(4<<20), nil)
	defer cache.Close()

	key := cubeTestKey("gen-case")
	staleVal := smallTestResolvedCube(t, "stale-v1")
	freshVal := smallTestResolvedCube(t, "fresh-v2")

	slowStarted := make(chan struct{})
	releaseSlow := make(chan struct{})
	slowDone := make(chan error, 1)
	go func() {
		_, err := cache.getOrLoad(context.Background(), key, false, func(context.Context) (ResolvedCube, error) {
			close(slowStarted)
			<-releaseSlow
			return staleVal, nil
		})
		slowDone <- err
	}()

	<-slowStarted

	// Recompute starts later and finishes first.
	recomputeGot, err := cache.getOrLoad(WithRecompute(context.Background()), key, false, func(context.Context) (ResolvedCube, error) {
		return freshVal, nil
	})
	require.NoError(t, err)
	require.Equal(t, "fresh-v2", recomputeGot.Spec.Title)

	// Allow the older flight to finish; it must NOT overwrite fresh-v2.
	close(releaseSlow)
	require.NoError(t, <-slowDone)

	cached, err := cache.getOrLoad(context.Background(), key, false, func(context.Context) (ResolvedCube, error) {
		return ResolvedCube{}, errors.New("expected cached fresh-v2 entry")
	})
	require.NoError(t, err)
	require.Equal(t, "fresh-v2", cached.Spec.Title, "older flight must not overwrite newer recompute result")
}

// Falsely green if Close does not cancel a queued BuildLimiter.Acquire, or if
// closing one host closes the shared limiter for another host.
func TestHostCubeCache_CloseCancelsPendingAcquireWithoutClosingSharedLimiter(t *testing.T) {
	t.Parallel()

	sharedLimiter := NewReportBuildLimiter(1, 2)
	holdRelease, err := sharedLimiter.Acquire(context.Background())
	require.NoError(t, err)

	cacheA := newHostCubeCache(time.Minute, 8, 1<<20, 5*time.Second, resource.NewBudget(4<<20), sharedLimiter)
	cacheB := newHostCubeCache(time.Minute, 8, 1<<20, 5*time.Second, resource.NewBudget(4<<20), sharedLimiter)
	defer cacheB.Close()

	neverVal := smallTestResolvedCube(t, "never")
	errCh := make(chan error, 1)
	go func() {
		_, loadErr := cacheA.getOrLoad(context.Background(), cubeTestKey("queued"), true, func(context.Context) (ResolvedCube, error) {
			return neverVal, nil
		})
		errCh <- loadErr
	}()

	// Wait briefly so cacheA's worker enters sharedLimiter.Acquire queue, then close cacheA.
	time.Sleep(25 * time.Millisecond)
	cacheA.Close()

	select {
	case acquireErr := <-errCh:
		require.ErrorIs(t, acquireErr, context.Canceled)
	case <-time.After(3 * time.Second):
		t.Fatal("Close did not cancel pending BuildLimiter.Acquire")
	}

	// Releasing the held slot leaves the shared limiter healthy for cacheB.
	holdRelease()
	valB := smallTestResolvedCube(t, "from-B")
	gotB, err := cacheB.getOrLoad(context.Background(), cubeTestKey("host-b"), true, func(context.Context) (ResolvedCube, error) {
		return valB, nil
	})
	require.NoError(t, err)
	require.Equal(t, "from-B", gotB.Spec.Title)
}

// Falsely green if an already-admitted document build deadlocks waiting on a
// facet load queued behind the same BuildLimiter slot.
func TestHostCubeCache_AdmittedDocumentBuildNeverDeadlocksOnQueuedFacet(t *testing.T) {
	t.Parallel()

	limiter := NewReportBuildLimiter(1, 2)
	cache := newHostCubeCache(time.Minute, 8, 1<<20, 5*time.Second, resource.NewBudget(4<<20), limiter)
	defer cache.Close()

	key := cubeTestKey("no-deadlock")
	docVal := smallTestResolvedCube(t, "from-doc")
	facetFallbackVal := smallTestResolvedCube(t, "from-facet")

	// Simulate ReportCache.Materialize holding the sole BuildLimiter slot.
	docPermit, err := limiter.Acquire(context.Background())
	require.NoError(t, err)

	// Start a facet miss (admit=true) for the same key; it queues on limiter.
	var (
		facetWG  sync.WaitGroup
		facetVal ResolvedCube
		facetErr error
	)
	facetWG.Add(1)
	go func() {
		defer facetWG.Done()
		facetVal, facetErr = cache.getOrLoad(context.Background(), key, true, func(context.Context) (ResolvedCube, error) {
			return facetFallbackVal, nil
		})
	}()

	// Give facet goroutine time to publish into pendingAdmit and block on limiter.
	time.Sleep(25 * time.Millisecond)

	// Now the already-admitted document build (admit=false) runs for the SAME key.
	// It must NOT wait on the pending facet flight.
	gotDoc, err := cache.getOrLoad(context.Background(), key, false, func(context.Context) (ResolvedCube, error) {
		return docVal, nil
	})
	docPermit()
	require.NoError(t, err)
	require.Equal(t, "from-doc", gotDoc.Spec.Title)

	facetWG.Wait()
	require.NoError(t, facetErr)
	require.Equal(t, "from-doc", facetVal.Spec.Title, "queued facet must reuse the cached document cube once unblocked")
}

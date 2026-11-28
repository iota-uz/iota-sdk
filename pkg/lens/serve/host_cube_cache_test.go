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
	lensruntime "github.com/iota-uz/iota-sdk/pkg/lens/runtime"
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
// or if the old abandoned worker deletes a replacement flight registered while
// the old worker is still exiting.
func TestHostCubeCache_AbandonedFlightNotJoinable(t *testing.T) {
	t.Parallel()

	cache := newHostCubeCache(time.Minute, 8, 1<<20, 5*time.Second, resource.NewBudget(4<<20), NewReportBuildLimiter(4, 0))
	defer cache.Close()

	key := cubeTestKey("abandon-case")
	canonical, err := key.canonical()
	require.NoError(t, err)

	firstStarted := make(chan struct{})
	firstRelease := make(chan struct{})
	firstWorkerDone := make(chan struct{})
	replaceStarted := make(chan struct{})
	replaceRelease := make(chan struct{})
	replacementVal := smallTestResolvedCube(t, "fresh")

	ctx1, cancel1 := context.WithCancel(context.Background())
	errCh := make(chan error, 1)
	go func() {
		_, loadErr := cache.getOrLoad(ctx1, key, true, func(loadCtx context.Context) (ResolvedCube, error) {
			defer close(firstWorkerDone)
			close(firstStarted)
			<-firstRelease
			return ResolvedCube{}, loadCtx.Err()
		})
		errCh <- loadErr
	}()

	<-firstStarted
	cancel1()
	require.ErrorIs(t, <-errCh, context.Canceled)

	// Start a replacement flight while the old abandoned worker is still blocked.
	var (
		replaceVal ResolvedCube
		replaceErr error
		replaceWG  sync.WaitGroup
	)
	replaceWG.Add(1)
	go func() {
		defer replaceWG.Done()
		replaceVal, replaceErr = cache.getOrLoad(context.Background(), key, true, func(context.Context) (ResolvedCube, error) {
			close(replaceStarted)
			<-replaceRelease
			return replacementVal, nil
		})
	}()
	<-replaceStarted

	// Release the old abandoned worker and wait for it to fully exit while the
	// replacement flight is still active.
	close(firstRelease)
	<-firstWorkerDone

	// Confirm the replacement flight is still registered (old worker did not delete it).
	cache.mu.Lock()
	activeFlight := cache.flights[canonical]
	cache.mu.Unlock()
	require.NotNil(t, activeFlight, "exiting abandoned worker must not delete the replacement flight")

	close(replaceRelease)
	replaceWG.Wait()
	require.NoError(t, replaceErr)
	require.Equal(t, "fresh", replaceVal.Spec.Title)

	hit, err := cache.getOrLoad(context.Background(), key, true, func(context.Context) (ResolvedCube, error) {
		return ResolvedCube{}, errors.New("expected cache hit from replacement flight")
	})
	require.NoError(t, err)
	require.Equal(t, "fresh", hit.Spec.Title)
}

// Falsely green if retained cube bytes (including Request.Overrides) are not
// reserved, released on Close, or skipped when oversized.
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

	// 2. Oversized Spec.Data (> maxEntryBytes) is served without caching.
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

	// 3. Oversized Request.Overrides (> maxEntryBytes) is also accounted and served without caching.
	bigOverrideVal := smallTestResolvedCube(t, "big-override")
	bigOverrideVal.Request = lensruntime.Request{
		Overrides: map[string]any{"huge": strings.Repeat("y", 4096)},
	}
	var overrideLoads atomic.Int32
	for range 2 {
		gotOv, ovErr := cache.getOrLoad(context.Background(), cubeTestKey("k-big-override"), false, func(context.Context) (ResolvedCube, error) {
			overrideLoads.Add(1)
			return bigOverrideVal, nil
		})
		require.NoError(t, ovErr)
		require.Equal(t, "big-override", gotOv.Spec.Title)
	}
	require.Equal(t, int32(2), overrideLoads.Load(), "cube with oversized Request.Overrides must not bypass byte budget")

	// 4. Close releases every retained byte reservation back to the shared budget.
	cache.Close()
	require.Zero(t, budget.Used(), "Close must release all cube cache budget reservations")
}

// Falsely green if a slower earlier load overwrites a fresher recompute entry,
// or if an eviction drops the generation watermark while an older loadDirect is
// still active.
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
		_, err := cache.getOrLoad(WithRecompute(context.Background()), key, false, func(context.Context) (ResolvedCube, error) {
			close(slowStarted)
			<-releaseSlow
			return staleVal, nil
		})
		slowDone <- err
	}()

	<-slowStarted

	// Recompute starts later, finishes first, and is then reclaimed from the cache.
	recomputeGot, err := cache.getOrLoad(WithRecompute(context.Background()), key, false, func(context.Context) (ResolvedCube, error) {
		return freshVal, nil
	})
	require.NoError(t, err)
	require.Equal(t, "fresh-v2", recomputeGot.Spec.Title)

	// Reclaim the entry while the older loadDirect is still active; latestGen
	// must stay pinned so the older loadDirect cannot publish stale-v1.
	reclaimed := cache.Reclaim(1 << 20)
	require.Positive(t, reclaimed)

	close(releaseSlow)
	require.NoError(t, <-slowDone)

	// Key must miss (stale-v1 was NOT stored after fresh-v2).
	v3 := smallTestResolvedCube(t, "v3")
	got, err := cache.getOrLoad(context.Background(), key, false, func(context.Context) (ResolvedCube, error) {
		return v3, nil
	})
	require.NoError(t, err)
	require.Equal(t, "v3", got.Spec.Title, "older direct load must not store stale value after newer load was evicted")
}

// Falsely green if an admitted caller (admit=false) returns early on cancel
// while its cube callback is still running, allowing its BuildLimiter permit to
// be released prematurely.
func TestHostCubeCache_AdmittedDocumentBuildHoldsPermitUntilCallbackExits(t *testing.T) {
	t.Parallel()

	cache := newHostCubeCache(time.Minute, 8, 1<<20, 5*time.Second, resource.NewBudget(4<<20), NewReportBuildLimiter(1, 0))
	defer cache.Close()

	key := cubeTestKey("sync-admit-false")
	started := make(chan struct{})
	releaseCallback := make(chan struct{})
	var callbackExited atomic.Bool

	ctx, cancel := context.WithCancel(context.Background())
	returned := make(chan error, 1)
	go func() {
		_, err := cache.getOrLoad(ctx, key, false, func(loadCtx context.Context) (ResolvedCube, error) {
			close(started)
			<-releaseCallback
			callbackExited.Store(true)
			return ResolvedCube{}, loadCtx.Err()
		})
		returned <- err
	}()

	<-started
	cancel()

	// getOrLoad(admit=false) must NOT return before the callback finishes unwinding.
	select {
	case err := <-returned:
		t.Fatalf("admit=false returned before callback exited: %v", err)
	case <-time.After(30 * time.Millisecond):
	}
	require.False(t, callbackExited.Load())

	close(releaseCallback)
	require.ErrorIs(t, <-returned, context.Canceled)
	require.True(t, callbackExited.Load())
}

// Falsely green if cancelling the synchronous owner (admit=false) does not
// release its waiter reference, leaving workCtx uncancelled after the last
// joined sibling also cancels.
func TestHostCubeCache_AdmittedOwnerThenSiblingCancelCancelsWorkImmediately(t *testing.T) {
	t.Parallel()

	cache := newHostCubeCache(time.Minute, 8, 1<<20, 30*time.Second, resource.NewBudget(4<<20), NewReportBuildLimiter(4, 0))
	defer cache.Close()

	key := cubeTestKey("owner-then-sibling-cancel")
	canonical, err := key.canonical()
	require.NoError(t, err)

	loadStarted := make(chan struct{})
	workCanceled := make(chan struct{})

	ownerCtx, cancelOwner := context.WithCancel(context.Background())
	ownerErrCh := make(chan error, 1)
	go func() {
		_, loadErr := cache.getOrLoad(ownerCtx, key, false, func(loadCtx context.Context) (ResolvedCube, error) {
			close(loadStarted)
			<-loadCtx.Done()
			close(workCanceled)
			return ResolvedCube{}, loadCtx.Err()
		})
		ownerErrCh <- loadErr
	}()
	<-loadStarted

	// Sibling joins the owner's in-flight load.
	siblingCtx, cancelSibling := context.WithCancel(context.Background())
	siblingErrCh := make(chan error, 1)
	go func() {
		_, waitErr := cache.getOrLoad(siblingCtx, key, true, func(context.Context) (ResolvedCube, error) {
			return ResolvedCube{}, errors.New("sibling should join existing flight, not invoke loader")
		})
		siblingErrCh <- waitErr
	}()

	require.Eventually(t, func() bool {
		cache.mu.Lock()
		flight := cache.flights[canonical]
		waiters := 0
		if flight != nil {
			waiters = flight.waiters
		}
		cache.mu.Unlock()
		return waiters == 2
	}, 3*time.Second, 2*time.Millisecond, "sibling must join owner's flight")

	// Cancel the owner first: live sibling must keep work running.
	cancelOwner()
	require.Eventually(t, func() bool {
		cache.mu.Lock()
		flight := cache.flights[canonical]
		waiters := 0
		if flight != nil {
			waiters = flight.waiters
		}
		cache.mu.Unlock()
		return waiters == 1
	}, 3*time.Second, 2*time.Millisecond, "owner cancellation must decrement flight.waiters to 1")

	select {
	case <-workCanceled:
		t.Fatal("work must remain active while sibling is still waiting")
	case <-time.After(20 * time.Millisecond):
	}

	// Now cancel the sibling: work must cancel immediately (well before the 30s buildTimeout).
	cancelSibling()
	select {
	case <-workCanceled:
	case <-time.After(3 * time.Second):
		t.Fatal("work was not cancelled after both owner and sibling cancelled")
	}
	require.ErrorIs(t, <-siblingErrCh, context.Canceled)
	require.ErrorIs(t, <-ownerErrCh, context.Canceled)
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

	// Deterministically observe cacheA's worker queued in sharedLimiter before closing.
	require.Eventually(t, func() bool {
		sharedLimiter.mu.Lock()
		admitted := sharedLimiter.admitted
		sharedLimiter.mu.Unlock()
		return admitted == 2
	}, 3*time.Second, 2*time.Millisecond, "cacheA must enter BuildLimiter queue before Close")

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
	canonical, err := key.canonical()
	require.NoError(t, err)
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

	// Deterministically wait until the facet flight is registered in pendingAdmit.
	require.Eventually(t, func() bool {
		cache.mu.Lock()
		_, queued := cache.pendingAdmit[canonical]
		cache.mu.Unlock()
		return queued
	}, 3*time.Second, 2*time.Millisecond, "facet miss must enter pendingAdmit before document build starts")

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

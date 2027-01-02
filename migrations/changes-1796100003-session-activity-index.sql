-- +migrate Up notransaction
-- A cancelled concurrent build can leave an invalid index behind.
DROP INDEX CONCURRENTLY IF EXISTS public.sessions_user_activity_idx;
CREATE INDEX CONCURRENTLY sessions_user_activity_idx
    ON public.sessions (tenant_id, user_id, COALESCE(last_activity_at, created_at) DESC);

-- +migrate Down notransaction
DROP INDEX CONCURRENTLY IF EXISTS public.sessions_user_activity_idx;

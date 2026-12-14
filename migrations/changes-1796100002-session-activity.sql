-- +migrate Up
ALTER TABLE public.sessions ADD COLUMN last_activity_at timestamptz;
CREATE INDEX sessions_user_activity_idx
    ON public.sessions (tenant_id, user_id, COALESCE(last_activity_at, created_at) DESC);

-- +migrate Down
DROP INDEX public.sessions_user_activity_idx;
ALTER TABLE public.sessions DROP COLUMN last_activity_at;

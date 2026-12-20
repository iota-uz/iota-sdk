-- +migrate Up
ALTER TABLE public.sessions ADD COLUMN last_activity_at timestamptz;
-- +migrate Down
ALTER TABLE public.sessions DROP COLUMN last_activity_at;

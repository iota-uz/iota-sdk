-- +migrate Up notransaction
-- A cancelled concurrent build can leave an invalid index behind.
DROP INDEX CONCURRENTLY IF EXISTS public.uploads_path_idx;
CREATE INDEX CONCURRENTLY uploads_path_idx ON public.uploads USING hash (path);

-- +migrate Down notransaction
DROP INDEX CONCURRENTLY IF EXISTS public.uploads_path_idx;

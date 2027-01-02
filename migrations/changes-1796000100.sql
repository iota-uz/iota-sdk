-- Uploads record who may read them: visibility selects the private or the
-- public bucket, uploaded_by the user whose own upload stays readable to them.
-- Existing rows stay private with an unknown uploader.

-- +migrate Up
ALTER TABLE public.uploads
    ADD COLUMN visibility varchar(16) NOT NULL DEFAULT 'private',
    ADD COLUMN uploaded_by bigint REFERENCES public.users (id) ON DELETE SET NULL,
    ADD CONSTRAINT uploads_visibility_check CHECK (visibility IN ('private', 'public'));

-- +migrate Down
ALTER TABLE public.uploads
    DROP CONSTRAINT IF EXISTS uploads_visibility_check,
    DROP COLUMN IF EXISTS uploaded_by,
    DROP COLUMN IF EXISTS visibility;

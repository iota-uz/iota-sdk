-- +migrate Up
-- Nullable columns without a default: the tables are not rewritten or scanned.
-- IF NOT EXISTS lets an application that already applied a copy run it again.
ALTER TABLE employees
    ADD COLUMN IF NOT EXISTS level varchar(32),
    ADD COLUMN IF NOT EXISTS employment_status varchar(32);

-- +migrate Down
ALTER TABLE employees
    DROP COLUMN IF EXISTS level,
    DROP COLUMN IF EXISTS employment_status;

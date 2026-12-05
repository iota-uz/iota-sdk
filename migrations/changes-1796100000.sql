-- Notifications as automation graphs (#1351).
--
-- core.notification_cutovers: the outbox position at which a tenant's event
-- notifications moved from rule routing (the outbox bridge) to notification
-- graphs. Deleting the row returns the tenant to rule routing.
--
-- core.notification_cutover_events: the events the cutover handed to the
-- graphs, each with the outbox position after which the graphs deliver it. The
-- bridge delivers an event's rows up to its position (every row of an event
-- not listed), the graphs' triggers start after it, so each outbox row is
-- delivered by exactly one path. The migration hands over every event a graph
-- can start on then; an event that becomes one later is handed over in the
-- transaction that enables a trigger delivering it, at that trigger's position.
--
-- core.notification_dispatches.source: who queued a rule-mode job. The outbox
-- bridge and explicit sends keep '' (one job per event identity, as before); a
-- notifications.deliver_rule step queues its own job per graph and node, so two
-- graphs delivering one event to different people both deliver, while the
-- notice and its deliveries stay shared and unique per recipient and channel.
--
-- automation.automations.scope: the author scope whose holders may author and
-- enable the graph without Automations.Author ('notifications' for a graph of
-- event triggers, branch, notifications.deliver_rule and end nodes only).
--
-- 'migration' is the origin of the graphs the rule migration creates and saves.
--
-- automation.runs.trigger_event_seq: the outbox position of the run's trigger event (trigger_event_id), so a
-- step that runs after the outbox row was pruned still knows which path delivers the event's notification.
--
-- automation.notification_migrations: where a tenant's rule migration stands.
-- pending: its graphs exist and are not all enabled yet (nobody may own them):
-- the rules keep delivering until they are and the cutover is written.
-- migrated: the cutover is written. rolled_back: the cutover was deleted and
-- the graphs disabled; the background migration leaves the tenant alone.

-- +migrate Up
CREATE TABLE core.notification_cutovers (
    tenant_id uuid PRIMARY KEY REFERENCES tenants (id) ON DELETE CASCADE,
    cutover_seq bigint NOT NULL CHECK (cutover_seq >= 0),
    migrated_at timestamptz NOT NULL DEFAULT now()
);

CREATE TABLE core.notification_cutover_events (
    tenant_id uuid NOT NULL REFERENCES core.notification_cutovers (tenant_id) ON DELETE CASCADE,
    event_key text NOT NULL,
    cutover_seq bigint NOT NULL CHECK (cutover_seq >= 0),
    PRIMARY KEY (tenant_id, event_key)
);

ALTER TABLE core.notification_dispatches
    ADD COLUMN source text NOT NULL DEFAULT '';

ALTER TABLE core.notification_dispatches
    DROP CONSTRAINT notification_dispatches_tenant_id_event_key_event_id_key;

ALTER TABLE core.notification_dispatches
    ADD CONSTRAINT notification_dispatches_source_key UNIQUE (tenant_id, event_key, event_id, source);

ALTER TABLE automation.automations
    ADD COLUMN scope text NOT NULL DEFAULT '';

ALTER TABLE automation.automations
    DROP CONSTRAINT automations_created_origin_check;

ALTER TABLE automation.automations
    ADD CONSTRAINT automations_created_origin_check CHECK (created_origin = ANY (ARRAY['human'::text, 'agent'::text, 'migration'::text]));

ALTER TABLE automation.versions
    DROP CONSTRAINT versions_saved_origin_check;

ALTER TABLE automation.versions
    ADD CONSTRAINT versions_saved_origin_check CHECK (saved_origin = ANY (ARRAY['human'::text, 'agent'::text, 'migration'::text]));

ALTER TABLE automation.runs
    ADD COLUMN trigger_event_seq bigint;

CREATE INDEX automations_scope_idx ON automation.automations (tenant_id, scope)
WHERE
    scope <> '' AND deleted_at IS NULL;

CREATE TABLE automation.notification_migrations (
    tenant_id uuid PRIMARY KEY REFERENCES tenants (id) ON DELETE CASCADE,
    state text NOT NULL CHECK (state IN ('pending', 'migrated', 'rolled_back')),
    -- The migrated graphs that deliver: enabled together when the migration completes.
    graphs uuid[] NOT NULL DEFAULT '{}',
    -- The events graphs could start on when the migration was planned: the cutover hands over these only,
    -- so an event that became one while the migration waited stays on its rule (no trigger delivers it yet).
    events text[] NOT NULL DEFAULT '{}',
    updated_at timestamptz NOT NULL DEFAULT now()
);

-- +migrate Down
-- A graph node's dispatch job still running would lose its remaining recipients
-- with its source: wait until they are done. The lock keeps a new one from
-- being queued between the check and the delete below.
LOCK TABLE core.notification_dispatches IN SHARE ROW EXCLUSIVE MODE;

-- +migrate StatementBegin
DO $$
BEGIN
    IF EXISTS (
        SELECT
            1
        FROM
            core.notification_dispatches
        WHERE
            source <> '' AND completed_at IS NULL) THEN
    RAISE EXCEPTION 'notification dispatch jobs of graphs are still running: retry the downgrade once they complete';
END IF;
    -- A tenant on notification graphs has outbox rows the bridge skipped: only a rollback
    -- (notifygraphs.Service.Rollback) hands them back to the rules before its cutover goes.
    IF EXISTS (
        SELECT
            1
        FROM
            core.notification_cutovers) THEN
    RAISE EXCEPTION 'tenants are on notification graphs: roll each back (notifygraphs.Service.Rollback) before the downgrade';
END IF;
END
$$;
-- +migrate StatementEnd

DROP TABLE automation.notification_migrations;

ALTER TABLE automation.runs
    DROP COLUMN trigger_event_seq;

DROP INDEX automation.automations_scope_idx;

ALTER TABLE automation.versions
    DROP CONSTRAINT versions_saved_origin_check;

UPDATE
    automation.versions
SET
    saved_origin = 'human'
WHERE
    saved_origin = 'migration';

ALTER TABLE automation.versions
    ADD CONSTRAINT versions_saved_origin_check CHECK (saved_origin = ANY (ARRAY['human'::text, 'agent'::text]));

ALTER TABLE automation.automations
    DROP CONSTRAINT automations_created_origin_check;

UPDATE
    automation.automations
SET
    created_origin = 'human'
WHERE
    created_origin = 'migration';

ALTER TABLE automation.automations
    ADD CONSTRAINT automations_created_origin_check CHECK (created_origin = ANY (ARRAY['human'::text, 'agent'::text]));

ALTER TABLE automation.automations
    DROP COLUMN scope;

DELETE FROM core.notification_dispatches
WHERE source <> '';

ALTER TABLE core.notification_dispatches
    DROP CONSTRAINT notification_dispatches_source_key;

ALTER TABLE core.notification_dispatches
    ADD CONSTRAINT notification_dispatches_tenant_id_event_key_event_id_key UNIQUE (tenant_id, event_key, event_id);

ALTER TABLE core.notification_dispatches
    DROP COLUMN source;

DROP TABLE core.notification_cutover_events;

DROP TABLE core.notification_cutovers;

-- Foundation: runtime settings, application log, access log, audit trail.
-- Household-owned tables arrive with identity (m0-3); household_id columns
-- here are plain uuids until that table exists.

-- +goose Up

-- Runtime settings edited in the admin panel. Only keys declared in the Go
-- registry (internal/settings) are read; unknown rows are ignored. Exactly
-- one of value (plain JSON) and secret (secretbox ciphertext of the JSON) is
-- set. household_id is NULL for system scope; household scope comes later.
CREATE TABLE setting (
    id           bigint GENERATED ALWAYS AS IDENTITY PRIMARY KEY,
    key          text        NOT NULL CHECK (key ~ '^[a-z][a-z0-9_]*(\.[a-z][a-z0-9_]*)+$'),
    household_id uuid,
    value        jsonb,
    secret       bytea,
    updated_at   timestamptz NOT NULL DEFAULT now(),
    updated_by   uuid,
    CONSTRAINT setting_one_value CHECK ((value IS NULL) <> (secret IS NULL)),
    CONSTRAINT setting_key_scope UNIQUE NULLS NOT DISTINCT (key, household_id)
);

-- Tell every server process which key changed, so caches reload it.
-- +goose StatementBegin
CREATE FUNCTION notify_setting_changed() RETURNS trigger
LANGUAGE plpgsql AS $$
BEGIN
    PERFORM pg_notify('setting_changed', COALESCE(NEW.key, OLD.key));
    RETURN NULL;
END
$$;
-- +goose StatementEnd

CREATE TRIGGER setting_changed
    AFTER INSERT OR UPDATE OR DELETE ON setting
    FOR EACH ROW EXECUTE FUNCTION notify_setting_changed();

-- Application log, written in batches by the slog DB sink and shown in the
-- admin panel. level is the slog level (-4 debug, 0 info, 4 warn, 8 error).
CREATE TABLE app_log (
    id         bigint GENERATED ALWAYS AS IDENTITY PRIMARY KEY,
    time       timestamptz NOT NULL,
    level      smallint    NOT NULL,
    msg        text        NOT NULL,
    attrs      jsonb       NOT NULL DEFAULT '{}',
    request_id text,
    user_id    uuid
);
CREATE INDEX app_log_time ON app_log (time);
CREATE INDEX app_log_level_time ON app_log (level, time);
CREATE INDEX app_log_request_id ON app_log (request_id) WHERE request_id IS NOT NULL;

-- One row per API request, written in batches. Retention: retention.access_log_days.
CREATE TABLE access_log (
    id           bigint      GENERATED ALWAYS AS IDENTITY PRIMARY KEY,
    time         timestamptz NOT NULL,
    request_id   text        NOT NULL,
    user_id      uuid,
    session_id   uuid,
    household_id uuid,
    method       text        NOT NULL,
    route        text        NOT NULL,
    path         text        NOT NULL,
    status       smallint    NOT NULL,
    duration_ms  integer     NOT NULL,
    ip           inet,
    user_agent   text        NOT NULL DEFAULT ''
);
CREATE INDEX access_log_time ON access_log (time);
CREATE INDEX access_log_user_time ON access_log (user_id, time) WHERE user_id IS NOT NULL;

-- Security events and mutations, written in the same transaction as the
-- change. Retention: retention.audit_days.
CREATE TABLE audit_event (
    id           bigint      GENERATED ALWAYS AS IDENTITY PRIMARY KEY,
    time         timestamptz NOT NULL DEFAULT now(),
    actor_id     uuid,
    household_id uuid,
    action       text        NOT NULL CHECK (action ~ '^[a-z][a-z0-9_]*(\.[a-z][a-z0-9_]*)+$'),
    target_type  text        NOT NULL DEFAULT '',
    target_id    text        NOT NULL DEFAULT '',
    before       jsonb,
    after        jsonb,
    request_id   text,
    session_id   uuid,
    ip           inet
);
CREATE INDEX audit_event_time ON audit_event (time);
CREATE INDEX audit_event_actor_time ON audit_event (actor_id, time) WHERE actor_id IS NOT NULL;
CREATE INDEX audit_event_action_time ON audit_event (action, time);
CREATE INDEX audit_event_target ON audit_event (target_type, target_id);

-- +goose Down
DROP TABLE audit_event;
DROP TABLE access_log;
DROP TABLE app_log;
DROP TRIGGER setting_changed ON setting;
DROP FUNCTION notify_setting_changed();
DROP TABLE setting;

-- Identity: users signed in through Pocket ID (OIDC), the household and its
-- people, browser sessions, in-flight login ceremonies and device tokens.
-- Additive only: the previous release keeps working against this schema.

-- +goose Up

-- A person who can sign in. Credentials live with the identity provider;
-- identity_link maps its (issuer, subject) to the user. is_admin mirrors the
-- admins group at the user's last login.
CREATE TABLE app_user (
    id            uuid        PRIMARY KEY,
    display_name  text        NOT NULL CHECK (length(display_name) BETWEEN 1 AND 80),
    email         text        NOT NULL DEFAULT '',
    avatar_url    text        NOT NULL DEFAULT '',
    status        text        NOT NULL DEFAULT 'active' CHECK (status IN ('active', 'disabled')),
    is_admin      boolean     NOT NULL DEFAULT false,
    theme         text        NOT NULL DEFAULT 'system' CHECK (theme IN ('light', 'dark', 'system')),
    created_at    timestamptz NOT NULL DEFAULT now(),
    updated_at    timestamptz NOT NULL DEFAULT now(),
    last_login_at timestamptz
);

-- (provider, subject) is a verified identity: provider is "oidc:<issuer>",
-- subject the IdP's stable `sub`. A user may link several.
CREATE TABLE identity_link (
    id           uuid        PRIMARY KEY,
    user_id      uuid        NOT NULL REFERENCES app_user (id) ON DELETE CASCADE,
    provider     text        NOT NULL,
    subject      text        NOT NULL,
    created_at   timestamptz NOT NULL DEFAULT now(),
    last_used_at timestamptz,
    CONSTRAINT identity_link_subject UNIQUE (provider, subject)
);
CREATE INDEX identity_link_user ON identity_link (user_id);

CREATE TABLE household (
    id         uuid        PRIMARY KEY,
    name       text        NOT NULL CHECK (length(name) BETWEEN 1 AND 80),
    created_at timestamptz NOT NULL DEFAULT now(),
    created_by uuid        REFERENCES app_user (id) ON DELETE SET NULL
);

CREATE TABLE membership (
    user_id      uuid        NOT NULL REFERENCES app_user (id) ON DELETE CASCADE,
    household_id uuid        NOT NULL REFERENCES household (id) ON DELETE CASCADE,
    role         text        NOT NULL CHECK (role IN ('owner', 'member')),
    created_at   timestamptz NOT NULL DEFAULT now(),
    PRIMARY KEY (user_id, household_id)
);
CREATE INDEX membership_household ON membership (household_id);

-- Who spending belongs to. Every member has one; a person without a login
-- (user_id NULL) can be added later. Accounts reference persons, and a joint
-- account lists several.
CREATE TABLE person (
    id           uuid        PRIMARY KEY,
    household_id uuid        NOT NULL REFERENCES household (id) ON DELETE CASCADE,
    user_id      uuid        UNIQUE REFERENCES app_user (id) ON DELETE SET NULL,
    display_name text        NOT NULL CHECK (length(display_name) BETWEEN 1 AND 80),
    created_at   timestamptz NOT NULL DEFAULT now()
);
CREATE INDEX person_household ON person (household_id);

-- Browser sessions. Only the SHA-256 of the cookie token is stored.
-- admin_checked_at is when the IdP last vouched for the admin group.
CREATE TABLE session (
    id               uuid        PRIMARY KEY,
    token_hash       bytea       NOT NULL UNIQUE,
    user_id          uuid        NOT NULL REFERENCES app_user (id) ON DELETE CASCADE,
    created_at       timestamptz NOT NULL DEFAULT now(),
    last_seen_at     timestamptz NOT NULL DEFAULT now(),
    expires_at       timestamptz NOT NULL,
    revoked_at       timestamptz,
    admin_checked_at timestamptz NOT NULL DEFAULT now(),
    id_token         bytea,
    ip               inet,
    user_agent       text        NOT NULL DEFAULT ''
);
CREATE INDEX session_by_user ON session (user_id);
CREATE INDEX session_expires ON session (expires_at);

-- In-flight login ceremonies: the server half of an authorization request,
-- consumed (deleted) exactly once by the callback. Keyed by the SHA-256 of
-- the `state` value.
CREATE TABLE auth_ceremony (
    state_hash    bytea       PRIMARY KEY,
    nonce         text        NOT NULL,
    code_verifier text        NOT NULL,
    next          text        NOT NULL,
    expires_at    timestamptz NOT NULL
);
CREATE INDEX auth_ceremony_expires ON auth_ceremony (expires_at);

-- Long-lived bearer tokens for devices (the iOS Shortcut). Only the SHA-256
-- of the token is stored; scopes limit what it may do.
CREATE TABLE device_token (
    id           uuid        PRIMARY KEY,
    user_id      uuid        NOT NULL REFERENCES app_user (id) ON DELETE CASCADE,
    household_id uuid        NOT NULL REFERENCES household (id) ON DELETE CASCADE,
    name         text        NOT NULL CHECK (length(name) BETWEEN 1 AND 80),
    token_hash   bytea       NOT NULL UNIQUE,
    scopes       text[]      NOT NULL,
    created_at   timestamptz NOT NULL DEFAULT now(),
    last_used_at timestamptz,
    revoked_at   timestamptz
);
CREATE INDEX device_token_user ON device_token (user_id);

-- +goose Down
DROP TABLE device_token;
DROP TABLE auth_ceremony;
DROP TABLE session;
DROP TABLE person;
DROP TABLE membership;
DROP TABLE household;
DROP TABLE identity_link;
DROP TABLE app_user;

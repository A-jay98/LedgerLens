-- Recurring charges and goals. Everything else in Trends, Bills and Goals is
-- computed from txn_part on read. Additive only.

-- +goose Up

-- A repeating charge or income. The detector owns every column except status
-- 'cancelled'/'dismissed', which only the user sets and the detector keeps.
CREATE TABLE recurring_series (
    id             uuid        PRIMARY KEY,
    household_id   uuid        NOT NULL REFERENCES household (id) ON DELETE CASCADE,
    merchant_id    uuid        NOT NULL REFERENCES merchant (id) ON DELETE CASCADE,
    account_id     uuid        NOT NULL REFERENCES account (id) ON DELETE CASCADE,
    kind           text        NOT NULL CHECK (kind IN ('bill', 'subscription', 'income')),
    kind_source    text        NOT NULL DEFAULT 'auto' CHECK (kind_source IN ('auto', 'user')),
    cadence        text        NOT NULL CHECK (cadence IN ('weekly', 'biweekly', 'monthly', 'quarterly', 'yearly')),
    status         text        NOT NULL DEFAULT 'active' CHECK (status IN ('active', 'ended', 'cancelled', 'dismissed')),
    -- Signed like txn.amount_cents.
    last_cents     bigint      NOT NULL,
    previous_cents bigint,     -- amount before the latest price change
    changed_on     date,       -- when it changed
    min_cents      bigint      NOT NULL,
    max_cents      bigint      NOT NULL,
    first_on       date        NOT NULL,
    last_on        date        NOT NULL,
    next_on        date        NOT NULL,
    occurrences    integer     NOT NULL,
    -- Tells apart two series of one merchant, account and cadence (different amounts).
    variant        smallint    NOT NULL DEFAULT 0,
    -- Set when a new charge brought a cancelled series back; cleared when the user acts on it.
    reactivated_on date,
    updated_at     timestamptz NOT NULL DEFAULT now(),
    CONSTRAINT recurring_series_one UNIQUE (household_id, merchant_id, account_id, cadence, variant)
);

-- Which transactions a series is made of.
CREATE TABLE recurring_txn (
    series_id uuid NOT NULL REFERENCES recurring_series (id) ON DELETE CASCADE,
    txn_id    uuid NOT NULL REFERENCES txn (id) ON DELETE CASCADE,
    PRIMARY KEY (series_id, txn_id),
    CONSTRAINT recurring_txn_one UNIQUE (txn_id)
);

CREATE TABLE goal (
    id            uuid        PRIMARY KEY,
    household_id  uuid        NOT NULL REFERENCES household (id) ON DELETE CASCADE,
    kind          text        NOT NULL CHECK (kind IN ('kept_pct', 'category_cap')),
    category_id   uuid        REFERENCES category (id) ON DELETE CASCADE,
    target_pct    integer     CHECK (target_pct BETWEEN 1 AND 100),
    target_cents  bigint      CHECK (target_cents > 0),
    created_at    timestamptz NOT NULL DEFAULT now(),
    updated_at    timestamptz NOT NULL DEFAULT now(),
    CONSTRAINT goal_one UNIQUE NULLS NOT DISTINCT (household_id, kind, category_id),
    CONSTRAINT goal_shape CHECK (
        (kind = 'kept_pct' AND target_pct IS NOT NULL AND category_id IS NULL AND target_cents IS NULL) OR
        (kind = 'category_cap' AND target_cents IS NOT NULL AND category_id IS NOT NULL AND target_pct IS NULL))
);

-- +goose Down
DROP TABLE goal;
DROP TABLE recurring_txn;
DROP TABLE recurring_series;

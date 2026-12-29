-- +goose Up
-- The monthly story: when a month is complete, each person who has a login can
-- guess its total spending, see who was closer, and pick a dare for the next
-- month. One row per person and month. Expand-only: the previous release
-- ignores the table.
CREATE TABLE story_play (
    household_id     uuid        NOT NULL REFERENCES household (id) ON DELETE CASCADE,
    month            date        NOT NULL CHECK (month = date_trunc('month', month)::date),
    person_id        uuid        NOT NULL REFERENCES person (id) ON DELETE CASCADE,
    -- What the person thinks the month's spending came to. Set once, never changed.
    guess_cents      bigint      CHECK (guess_cents >= 0),
    guessed_at       timestamptz,
    -- The story is over for this person (they picked a dare, or none, or skipped).
    finished_at      timestamptz,
    -- The dare for the month after `month`. 'none' is a pick of no dare.
    dare_kind        text        CHECK (dare_kind IN ('none', 'keep_pct', 'under_total', 'category_under')),
    dare_pct         integer     CHECK (dare_pct BETWEEN 1 AND 100),
    dare_cents       bigint      CHECK (dare_cents > 0),
    dare_category_id uuid        REFERENCES category (id) ON DELETE SET NULL,
    created_at       timestamptz NOT NULL DEFAULT now(),
    PRIMARY KEY (household_id, month, person_id),
    CONSTRAINT story_guess_pair CHECK ((guess_cents IS NULL) = (guessed_at IS NULL)),
    CONSTRAINT story_dare_needs_finish CHECK (dare_kind IS NULL OR finished_at IS NOT NULL)
);

-- +goose Down
DROP TABLE story_play;

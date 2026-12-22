-- The identity provider groups the user presented at sign-in, so the admin
-- panel can refuse a change to the sign-in group settings that would lock the
-- person making it out. Additive: the previous release ignores the column
-- (its inserts take the default).

-- +goose Up
ALTER TABLE session ADD COLUMN groups text[] NOT NULL DEFAULT '{}';

-- +goose Down
ALTER TABLE session DROP COLUMN groups;

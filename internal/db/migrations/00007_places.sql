-- +goose Up
-- A place is a merchant the user has named. user_named merchants are never sent
-- to the LLM. Naming two merchants the same merges them: the one that is kept
-- takes the transactions and the other's key becomes an alias, so later
-- imports of that descriptor land on the kept merchant.
ALTER TABLE merchant ADD COLUMN user_named boolean NOT NULL DEFAULT false;

CREATE TABLE merchant_alias (
    household_id uuid NOT NULL REFERENCES household (id) ON DELETE CASCADE,
    key          text NOT NULL,
    merchant_id  uuid NOT NULL REFERENCES merchant (id) ON DELETE CASCADE,
    PRIMARY KEY (household_id, key)
);
CREATE INDEX merchant_alias_merchant ON merchant_alias (merchant_id);

-- +goose Down
DROP TABLE merchant_alias;
ALTER TABLE merchant DROP COLUMN user_named;

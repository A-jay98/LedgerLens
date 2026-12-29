-- +goose Up
-- Estimated splits: a charge at a shop that sells everything (a warehouse club)
-- with no receipt is split in the proportions of the household's past receipts
-- there. The parts are marked source 'estimate' so they never pass as exact, and
-- a receipt or a person's own parts replace them. Expand-only: the previous
-- release shows an estimate part as an ordinary part.

ALTER TABLE txn_split DROP CONSTRAINT txn_split_source_check;
ALTER TABLE txn_split ADD CONSTRAINT txn_split_source_check CHECK (source IN ('user', 'order', 'estimate'));

-- A person removed the estimate from this charge: never estimate it again.
ALTER TABLE txn ADD COLUMN estimate_declined boolean NOT NULL DEFAULT false;

-- +goose Down
DELETE FROM txn_split WHERE source = 'estimate';
ALTER TABLE txn DROP COLUMN estimate_declined;
ALTER TABLE txn_split DROP CONSTRAINT txn_split_source_check;
ALTER TABLE txn_split ADD CONSTRAINT txn_split_source_check CHECK (source IN ('user', 'order'));

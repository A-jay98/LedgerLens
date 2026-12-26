-- +goose Up
-- Shared spending: a transaction, split, rule or account default can say
-- "everyone in the household" instead of naming one person. Expand-only: the
-- previous release ignores these columns and sees shared rows as having no
-- person, and every column defaults to false.

ALTER TABLE txn ADD COLUMN shared boolean NOT NULL DEFAULT false;
ALTER TABLE txn_split ADD COLUMN shared boolean NOT NULL DEFAULT false;
ALTER TABLE rule ADD COLUMN set_shared boolean NOT NULL DEFAULT false;
ALTER TABLE account ADD COLUMN default_shared boolean NOT NULL DEFAULT false;

-- No CHECK ties shared to a NULL person on purpose: the previous release does not
-- know the flag and may write a person onto a shared row (a cascade pass resets it to
-- the primary holder). Rolling back must keep working, so shared wins over person_id
-- everywhere (the view, and the Go code which treats a shared row as having no person).

ALTER TABLE rule DROP CONSTRAINT rule_does_something;
ALTER TABLE rule ADD CONSTRAINT rule_does_something
    CHECK (num_nonnulls(set_category_id, set_person_id, set_kind) > 0 OR set_shared);

-- 'account' = the account's "shared by default" setting decided the person.
ALTER TABLE txn DROP CONSTRAINT txn_person_source_check;
ALTER TABLE txn ADD CONSTRAINT txn_person_source_check
    CHECK (person_source IN ('cardholder', 'rule', 'primary', 'user', 'account'));

-- One person's share of an amount split equally among n people. Shares add up
-- to the amount exactly: the leftover cents (|amount| mod n) go one each to
-- the people at positions 0.. of a ring that starts at a point derived from
-- the transaction, so the extra cent does not always land on the same person.
-- +goose StatementBegin
CREATE FUNCTION share_cents(amount bigint, n bigint, pos bigint, salt uuid) RETURNS bigint
LANGUAGE sql IMMUTABLE PARALLEL SAFE AS $$
    SELECT amount / n
         + CASE WHEN ((pos - abs(hashtextextended(salt::text, 0) % n)) % n + n) % n < abs(amount) % n
                THEN sign(amount)::bigint ELSE 0 END
$$;
-- +goose StatementEnd

-- Same columns as before plus shared, appended. A shared part becomes one row
-- per household person holding that person's share, so summing the view still
-- gives the household's true total and filtering by person gives their share.
-- A household with no people keeps one row with no person.
CREATE OR REPLACE VIEW txn_part AS
SELECT b.household_id, b.txn_id, b.split_id, b.account_id, b.merchant_id,
       b.posted_on, b.month,
       COALESCE(sh.share, b.amount_cents) AS amount_cents,
       b.category_id,
       COALESCE(sh.person_id, b.person_id) AS person_id,
       b.kind, b.flow, b.shared
FROM (
    SELECT t.household_id, t.id AS txn_id, s.id AS split_id, t.account_id, t.merchant_id,
           t.posted_on, date_trunc('month', t.posted_on::timestamp)::date AS month,
           COALESCE(s.amount_cents, t.amount_cents) AS amount_cents,
           CASE WHEN s.id IS NULL THEN t.category_id ELSE s.category_id END AS category_id,
           COALESCE(s.person_id, t.person_id) AS person_id,
           (CASE WHEN s.id IS NULL THEN t.shared ELSE s.shared OR (s.person_id IS NULL AND t.shared) END) AS shared,
           t.kind,
           (CASE
                WHEN t.kind IN ('transfer', 'card_payment') THEN 'none'
                WHEN t.kind = 'income' THEN 'in'
                WHEN t.kind = 'interest' AND t.amount_cents > 0 THEN 'in'
                ELSE 'out'
            END)::text AS flow
    FROM txn t
    LEFT JOIN txn_split s ON s.txn_id = t.id
) b
LEFT JOIN LATERAL (
    SELECT p.person_id, share_cents(b.amount_cents, p.n, p.pos, b.txn_id) AS share
    FROM (
        SELECT pe.id AS person_id,
               row_number() OVER (ORDER BY pe.created_at, pe.id) - 1 AS pos,
               count(*) OVER () AS n
        FROM person pe
        WHERE pe.household_id = b.household_id AND b.shared
    ) p
) sh ON b.shared;

-- +goose Down
-- Down restores the previous view; shared flags are dropped with their columns.
DROP VIEW txn_part;
CREATE VIEW txn_part AS
SELECT t.household_id, t.id AS txn_id, s.id AS split_id, t.account_id, t.merchant_id,
       t.posted_on, date_trunc('month', t.posted_on::timestamp)::date AS month,
       COALESCE(s.amount_cents, t.amount_cents) AS amount_cents,
       CASE WHEN s.id IS NULL THEN t.category_id ELSE s.category_id END AS category_id,
       COALESCE(s.person_id, t.person_id) AS person_id,
       t.kind,
       (CASE
            WHEN t.kind IN ('transfer', 'card_payment') THEN 'none'
            WHEN t.kind = 'income' THEN 'in'
            WHEN t.kind = 'interest' AND t.amount_cents > 0 THEN 'in'
            ELSE 'out'
        END)::text AS flow
FROM txn t
LEFT JOIN txn_split s ON s.txn_id = t.id;
DROP FUNCTION share_cents(bigint, bigint, bigint, uuid);
-- Shared meaning is lost on the way down: account-default rows go back to the primary holder
-- and rules that only set shared are removed.
UPDATE txn SET person_source = 'primary' WHERE person_source = 'account';
DELETE FROM rule WHERE set_shared AND num_nonnulls(set_category_id, set_person_id, set_kind) = 0;
ALTER TABLE txn DROP CONSTRAINT txn_person_source_check;
ALTER TABLE txn ADD CONSTRAINT txn_person_source_check CHECK (person_source IN ('cardholder', 'rule', 'primary', 'user'));
ALTER TABLE rule DROP CONSTRAINT rule_does_something;
ALTER TABLE rule ADD CONSTRAINT rule_does_something CHECK (num_nonnulls(set_category_id, set_person_id, set_kind) > 0);
ALTER TABLE account DROP COLUMN default_shared;
ALTER TABLE rule DROP COLUMN set_shared;
ALTER TABLE txn_split DROP COLUMN shared;
ALTER TABLE txn DROP COLUMN shared;

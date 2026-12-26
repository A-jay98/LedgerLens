-- name: ListHouseholdAccounts :many
SELECT a.id, a.name, a.institution, a.kind, a.last4, a.cycle_day, a.csv_profile, a.archived_at, a.default_shared,
       b.closing_cents AS balance_cents, b.period_end AS balance_on
FROM account a
LEFT JOIN LATERAL (
    SELECT i.closing_cents, i.period_end
    FROM import i
    WHERE i.account_id = a.id AND i.household_id = a.household_id AND i.status = 'committed'
    ORDER BY i.period_end DESC NULLS LAST, i.committed_at DESC
    LIMIT 1
) b ON true
WHERE a.household_id = $1
ORDER BY (a.archived_at IS NOT NULL), a.created_at, a.id;

-- name: ListHouseholdAccountHolders :many
SELECT h.account_id, h.person_id, h.role, h.card_last4, h.statement_name
FROM account_holder h
JOIN account a ON a.id = h.account_id
WHERE a.household_id = $1
ORDER BY (h.role <> 'primary'), h.person_id;

-- name: InsertAccount :exec
INSERT INTO account (id, household_id, name, institution, kind, last4, cycle_day, csv_profile, default_shared)
VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9);

-- name: LockHouseholdAccount :one
SELECT id, archived_at FROM account WHERE id = $1 AND household_id = $2 FOR UPDATE;

-- name: UpdateHouseholdAccount :exec
UPDATE account
SET name = $3, institution = $4, kind = $5, last4 = $6, cycle_day = $7, csv_profile = $8, default_shared = $9, updated_at = now()
WHERE id = $1 AND household_id = $2;

-- name: ArchiveHouseholdAccount :exec
UPDATE account SET archived_at = COALESCE(archived_at, now()), updated_at = now()
WHERE id = $1 AND household_id = $2;

-- name: DeleteAccountHolders :exec
DELETE FROM account_holder
WHERE account_id = @account_id::uuid
  AND EXISTS (SELECT 1 FROM account WHERE id = @account_id::uuid AND household_id = @household::uuid);

-- name: InsertAccountHolder :exec
INSERT INTO account_holder (account_id, person_id, role, card_last4, statement_name)
SELECT a.id, p.id, @role::text, @card_last4::text, @statement_name::text
FROM account a, person p
WHERE a.id = @account_id::uuid AND a.household_id = @household::uuid
  AND p.id = @person_id::uuid AND p.household_id = @household::uuid;

-- name: CountHouseholdAccountsIn :one
SELECT count(*) FROM account WHERE household_id = @household::uuid AND id = ANY(@ids::uuid[]);

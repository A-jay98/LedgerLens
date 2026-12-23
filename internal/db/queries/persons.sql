-- name: ListHouseholdPersons :many
SELECT p.id, p.display_name, (p.user_id IS NOT NULL)::boolean AS has_login,
       (SELECT count(*) FROM account_holder h WHERE h.person_id = p.id)::int AS accounts,
       ((SELECT count(*) FROM txn t WHERE t.person_id = p.id)
        + (SELECT count(*) FROM txn_split sp WHERE sp.person_id = p.id))::int AS transactions,
       (SELECT count(*) FROM rule r WHERE r.set_person_id = p.id)::int AS rules
FROM person p
WHERE p.household_id = $1
ORDER BY p.created_at, p.id;

-- name: CreateDetachedPerson :one
INSERT INTO person (id, household_id, display_name)
VALUES ($1, $2, $3)
RETURNING id, display_name, (user_id IS NOT NULL)::boolean AS has_login;

-- name: RenameHouseholdPerson :one
UPDATE person SET display_name = $3
WHERE id = $1 AND household_id = $2
RETURNING id, display_name, (user_id IS NOT NULL)::boolean AS has_login;

-- name: HouseholdPersonNameTaken :one
SELECT EXISTS (
    SELECT 1 FROM person
    WHERE household_id = @household::uuid AND lower(display_name) = lower(@name::text) AND id <> @skip_id::uuid
);

-- name: CountHouseholdPersonsIn :one
SELECT count(*) FROM person WHERE household_id = @household::uuid AND id = ANY(@ids::uuid[]);

-- name: LockHouseholdPerson :one
SELECT id, user_id FROM person WHERE id = @id::uuid AND household_id = @household::uuid FOR UPDATE;

-- name: DeleteHouseholdPerson :execrows
DELETE FROM person WHERE id = @id::uuid AND household_id = @household::uuid AND user_id IS NULL;

-- Reassigning a person's holdings. Where the target already holds an account the
-- source's row goes (promoting the target when the source was primary), the rest move.
-- name: MergeCollidingHolders :exec
UPDATE account_holder t
SET card_last4 = CASE WHEN t.card_last4 = '' THEN s.card_last4 ELSE t.card_last4 END,
    statement_name = CASE WHEN t.statement_name = '' THEN s.statement_name ELSE t.statement_name END
FROM account_holder s
WHERE s.person_id = @source::uuid AND t.person_id = @target::uuid AND s.account_id = t.account_id;

-- name: DropCollidingHolders :many
DELETE FROM account_holder s
WHERE s.person_id = @source::uuid
  AND EXISTS (SELECT 1 FROM account_holder t WHERE t.account_id = s.account_id AND t.person_id = @target::uuid)
RETURNING s.account_id, s.role;

-- name: PromoteHolderToPrimary :exec
UPDATE account_holder SET role = 'primary'
WHERE person_id = @target::uuid AND account_id = ANY(@accounts::uuid[]);

-- name: MoveHolders :exec
UPDATE account_holder SET person_id = @target::uuid WHERE person_id = @source::uuid;

-- name: MoveRulePerson :exec
UPDATE rule SET set_person_id = @target::uuid WHERE set_person_id = @source::uuid;

-- name: MoveTxnPerson :exec
UPDATE txn SET person_id = @target::uuid, updated_at = now() WHERE person_id = @source::uuid;

-- name: MoveSplitPerson :exec
UPDATE txn_split SET person_id = @target::uuid WHERE person_id = @source::uuid;

-- name: PersonInUse :one
SELECT (EXISTS (SELECT 1 FROM account_holder h WHERE h.person_id = @id::uuid)
    OR EXISTS (SELECT 1 FROM txn t WHERE t.person_id = @id::uuid)
    OR EXISTS (SELECT 1 FROM txn_split sp WHERE sp.person_id = @id::uuid)
    OR EXISTS (SELECT 1 FROM rule r WHERE r.set_person_id = @id::uuid))::boolean AS in_use;

-- name: ListAllHouseholdIDs :many
SELECT id FROM household ORDER BY created_at, id;

-- name: SeedCategory :exec
INSERT INTO category (id, household_id, parent_id, key, name, kind, color_slot, icon, sort)
VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9)
ON CONFLICT DO NOTHING;

-- name: GetCategoryIDByKey :one
SELECT id FROM category WHERE household_id = $1 AND key = $2;

-- name: MarkSeedApplied :one
INSERT INTO household_seed (household_id, key) VALUES ($1, $2)
ON CONFLICT DO NOTHING
RETURNING key;

-- name: InsertSeedRule :exec
INSERT INTO rule (id, household_id, source, priority, match_type, pattern, account_kind, direction,
                  set_category_id, set_kind)
VALUES ($1, $2, 'seed', 100, $3, $4, $5, $6, $7, $8);

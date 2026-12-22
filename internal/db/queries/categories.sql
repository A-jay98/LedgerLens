-- name: ListHouseholdCategories :many
SELECT id, parent_id, key, name, kind, color_slot, icon, sort, archived_at
FROM category c
WHERE household_id = $1
ORDER BY sort, name, id;


-- name: InsertHouseholdCategory :exec
INSERT INTO category (id, household_id, parent_id, key, name, kind, color_slot, icon, sort)
VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9);

-- name: UpdateHouseholdCategory :exec
UPDATE category
SET parent_id = $3, name = $4, kind = $5, color_slot = $6, icon = $7, sort = $8
WHERE id = $1 AND household_id = $2;

-- name: SetCategoryStyle :exec
UPDATE category SET kind = @kind::text, color_slot = @color_slot::smallint
WHERE household_id = @household::uuid AND id = ANY(@ids::uuid[]) AND (kind <> @kind::text OR color_slot <> @color_slot::smallint);

-- name: ArchiveHouseholdCategory :exec
UPDATE category SET archived_at = COALESCE(archived_at, now())
WHERE id = $1 AND household_id = $2;

-- name: CountRulesForCategory :one
SELECT count(*) FROM rule WHERE household_id = $1 AND set_category_id = $2;

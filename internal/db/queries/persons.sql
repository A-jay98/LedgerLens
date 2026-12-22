-- name: ListHouseholdPersons :many
SELECT id, display_name, (user_id IS NOT NULL)::boolean AS has_login
FROM person
WHERE household_id = $1
ORDER BY created_at, id;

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

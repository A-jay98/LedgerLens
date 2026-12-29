-- The monthly story. Every query filters on household_id.

-- name: StoryPlayers :many
-- People who can play: those with a login.
SELECT id, user_id, display_name FROM person
WHERE household_id = $1 AND user_id IS NOT NULL
ORDER BY created_at, id;

-- name: StoryPlays :many
SELECT month, person_id, guess_cents, finished_at, dare_kind, dare_pct, dare_cents, dare_category_id
FROM story_play WHERE household_id = $1 ORDER BY month, person_id;

-- name: StoryFocusByMonth :many
-- Spending per month, and how much of it sits on transactions still waiting
-- in Review, or estimated from past receipts (so its category or
-- owner is a guess).
SELECT p.month,
       (-sum(p.amount_cents))::bigint AS total_cents,
       (-COALESCE(sum(p.amount_cents) FILTER (WHERE t.review IS NOT NULL OR s.source = 'estimate'), 0))::bigint AS unsure_cents
FROM txn_part p JOIN txn t ON t.id = p.txn_id
LEFT JOIN txn_split s ON s.id = p.split_id
WHERE p.household_id = $1 AND p.flow = 'out'
GROUP BY p.month;

-- name: StoryGuess :one
-- Records a guess once. No row comes back when the person has already guessed
-- or finished.
INSERT INTO story_play (household_id, month, person_id, guess_cents, guessed_at)
VALUES ($1, $2, $3, $4, now())
ON CONFLICT (household_id, month, person_id) DO UPDATE
   SET guess_cents = EXCLUDED.guess_cents, guessed_at = now()
 WHERE story_play.guess_cents IS NULL AND story_play.finished_at IS NULL
RETURNING person_id;

-- name: StoryFinish :one
-- Ends the story for a person, with a dare or none. No row comes back when it
-- already ended.
INSERT INTO story_play (household_id, month, person_id, finished_at, dare_kind, dare_pct, dare_cents, dare_category_id)
VALUES ($1, $2, $3, now(), $4, $5, $6, $7)
ON CONFLICT (household_id, month, person_id) DO UPDATE
   SET finished_at = now(), dare_kind = EXCLUDED.dare_kind, dare_pct = EXCLUDED.dare_pct,
       dare_cents = EXCLUDED.dare_cents, dare_category_id = EXCLUDED.dare_category_id
 WHERE story_play.finished_at IS NULL
RETURNING person_id;

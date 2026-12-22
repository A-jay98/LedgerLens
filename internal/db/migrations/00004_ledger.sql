-- Accounts, uploaded files, imports and the ledger. Additive only: the
-- previous release keeps working against this schema.
--
-- Money is bigint cents, CAD. Amounts and balances are signed from the
-- household's side: money out and money owed are negative. A credit card that
-- owes $100 has balance -10000, so for every account
--   opening + sum(lines) = closing.
-- Every household-owned row carries household_id and every query filters on it.

-- +goose Up

CREATE TABLE account (
    id           uuid        PRIMARY KEY,
    household_id uuid        NOT NULL REFERENCES household (id) ON DELETE CASCADE,
    name         text        NOT NULL CHECK (length(name) BETWEEN 1 AND 80),
    institution  text        NOT NULL DEFAULT '',
    kind         text        NOT NULL CHECK (kind IN ('credit', 'chequing', 'savings')),
    last4        text        NOT NULL DEFAULT '' CHECK (last4 ~ '^([0-9]{4})?$'),
    currency     text        NOT NULL DEFAULT 'CAD' CHECK (currency = 'CAD'),
    -- Parser that last imported this account; helps detection, never required.
    parser_id    text        NOT NULL DEFAULT '',
    -- Column mapping for this account's CSV exports (statement.CSVProfile).
    csv_profile  jsonb,
    -- Day the statement period ends; NULL = learn it from past imports.
    cycle_day    smallint    CHECK (cycle_day BETWEEN 1 AND 31),
    archived_at  timestamptz,
    created_at   timestamptz NOT NULL DEFAULT now(),
    updated_at   timestamptz NOT NULL DEFAULT now()
);
CREATE INDEX account_household ON account (household_id);

-- Who holds an account. Exactly one primary; a joint account lists several.
-- statement_name and card_last4 match a statement's cardholder sections.
CREATE TABLE account_holder (
    account_id     uuid NOT NULL REFERENCES account (id) ON DELETE CASCADE,
    person_id      uuid NOT NULL REFERENCES person (id) ON DELETE CASCADE,
    role           text NOT NULL CHECK (role IN ('primary', 'joint', 'authorized')),
    card_last4     text NOT NULL DEFAULT '' CHECK (card_last4 ~ '^([0-9]{4})?$'),
    statement_name text NOT NULL DEFAULT '',
    PRIMARY KEY (account_id, person_id)
);
CREATE UNIQUE INDEX account_holder_one_primary ON account_holder (account_id) WHERE role = 'primary';
CREATE INDEX account_holder_person ON account_holder (person_id);

-- Categories: a tree. Top-level rows carry the colour slot (1..8 = cat-1..8,
-- 0 = cat-other) and icon. key is set on seeded rows so code can find them
-- whatever they are renamed to.
CREATE TABLE category (
    id           uuid        PRIMARY KEY,
    household_id uuid        NOT NULL REFERENCES household (id) ON DELETE CASCADE,
    parent_id    uuid        REFERENCES category (id),
    key          text,
    name         text        NOT NULL CHECK (length(name) BETWEEN 1 AND 60),
    kind         text        NOT NULL CHECK (kind IN ('spend', 'income')),
    color_slot   smallint    NOT NULL DEFAULT 0 CHECK (color_slot BETWEEN 0 AND 8),
    icon         text        NOT NULL DEFAULT 'dots',
    sort         integer     NOT NULL DEFAULT 0,
    archived_at  timestamptz,
    created_at   timestamptz NOT NULL DEFAULT now(),
    CONSTRAINT category_name UNIQUE NULLS NOT DISTINCT (household_id, parent_id, name),
    CONSTRAINT category_key UNIQUE (household_id, key),
    CONSTRAINT category_not_own_parent CHECK (parent_id <> id)
);
CREATE INDEX category_parent ON category (parent_id);

-- A merchant is a normalised descriptor (ledger.NormaliseMerchant). The
-- suggested_* columns are the LLM's one answer for it: suggested_at set means
-- it was asked and is never asked again.
CREATE TABLE merchant (
    id                    uuid        PRIMARY KEY,
    household_id          uuid        NOT NULL REFERENCES household (id) ON DELETE CASCADE,
    key                   text        NOT NULL,
    display_name          text        NOT NULL,
    suggested_category_id uuid        REFERENCES category (id) ON DELETE SET NULL,
    suggested_confidence  real        CHECK (suggested_confidence BETWEEN 0 AND 1),
    suggested_at          timestamptz,
    created_at            timestamptz NOT NULL DEFAULT now(),
    CONSTRAINT merchant_key UNIQUE (household_id, key)
);

-- First match wins, by priority (low first), then specificity, then id.
CREATE TABLE rule (
    id               uuid        PRIMARY KEY,
    household_id     uuid        NOT NULL REFERENCES household (id) ON DELETE CASCADE,
    source           text        NOT NULL CHECK (source IN ('user', 'llm', 'seed')),
    priority         integer     NOT NULL,
    match_type       text        NOT NULL CHECK (match_type IN ('merchant', 'prefix', 'contains', 'regex')),
    pattern          text        NOT NULL CHECK (length(pattern) BETWEEN 1 AND 200),
    account_id       uuid        REFERENCES account (id) ON DELETE CASCADE,
    account_kind     text        CHECK (account_kind IN ('credit', 'chequing', 'savings')),
    direction        text        CHECK (direction IN ('in', 'out')),
    min_abs_cents    bigint      CHECK (min_abs_cents >= 0),
    max_abs_cents    bigint      CHECK (max_abs_cents >= 0),
    set_category_id  uuid        REFERENCES category (id) ON DELETE CASCADE,
    set_person_id    uuid        REFERENCES person (id) ON DELETE CASCADE,
    set_kind         text        CHECK (set_kind IN ('spend', 'income', 'transfer', 'card_payment', 'refund', 'fee', 'interest')),
    created_at       timestamptz NOT NULL DEFAULT now(),
    created_by       uuid        REFERENCES app_user (id) ON DELETE SET NULL,
    CONSTRAINT rule_does_something CHECK (num_nonnulls(set_category_id, set_person_id, set_kind) > 0)
);
CREATE INDEX rule_household ON rule (household_id, priority);

-- Seeds already applied to a household (ledger.EnsureDefaults). A seeded row
-- the user deleted is not put back, and a re-run adds only what is new.
CREATE TABLE household_seed (
    household_id uuid NOT NULL REFERENCES household (id) ON DELETE CASCADE,
    key          text NOT NULL,
    PRIMARY KEY (household_id, key)
);

-- An original uploaded file, kept encrypted in the blob store.
CREATE TABLE statement_file (
    id           uuid        PRIMARY KEY,
    household_id uuid        NOT NULL REFERENCES household (id) ON DELETE CASCADE,
    sha256       text        NOT NULL CHECK (sha256 ~ '^[0-9a-f]{64}$'), -- also the blob ref
    filename     text        NOT NULL DEFAULT '',
    media_type   text        NOT NULL,
    size_bytes   bigint      NOT NULL,
    via          text        NOT NULL CHECK (via IN ('web', 'shortcut')),
    uploaded_by  uuid        REFERENCES app_user (id) ON DELETE SET NULL,
    created_at   timestamptz NOT NULL DEFAULT now(),
    CONSTRAINT statement_file_sha UNIQUE (household_id, sha256)
);

-- One attempt to turn a file into transactions. problem says why it is held.
CREATE TABLE import (
    id             uuid        PRIMARY KEY,
    household_id   uuid        NOT NULL REFERENCES household (id) ON DELETE CASCADE,
    file_id        uuid        NOT NULL REFERENCES statement_file (id) ON DELETE CASCADE,
    account_id     uuid        REFERENCES account (id) ON DELETE CASCADE,
    status         text        NOT NULL DEFAULT 'queued'
                   CHECK (status IN ('queued', 'needs_input', 'unbalanced', 'committed', 'failed', 'discarded')),
    problem        text        CHECK (problem IN ('unknown_layout', 'unreadable', 'parse_error', 'currency',
                                                  'account_unknown', 'balances_missing', 'overlap', 'unbalanced')),
    detail         text        NOT NULL DEFAULT '',
    parser_id      text        NOT NULL DEFAULT '',
    parser_version integer     NOT NULL DEFAULT 0,
    ocr_used       boolean     NOT NULL DEFAULT false,
    period_start   date,
    period_end     date,
    opening_cents  bigint,
    closing_cents  bigint,
    balance_source text        CHECK (balance_source IN ('statement', 'user', 'previous')),
    lines_cents    bigint,     -- sum of the parsed lines
    -- opening differs from the previous import's closing, or months are missing
    gap            boolean     NOT NULL DEFAULT false,
    allow_overlap  boolean     NOT NULL DEFAULT false,
    forced_by      uuid        REFERENCES app_user (id) ON DELETE SET NULL,
    forced_reason  text,
    created_at     timestamptz NOT NULL DEFAULT now(),
    updated_at     timestamptz NOT NULL DEFAULT now(),
    committed_at   timestamptz,
    CONSTRAINT import_committed CHECK (
        status <> 'committed' OR (account_id IS NOT NULL AND committed_at IS NOT NULL
            AND (forced_reason IS NOT NULL OR (opening_cents + lines_cents = closing_cents) IS TRUE)))
);
CREATE INDEX import_household ON import (household_id, created_at DESC);
CREATE INDEX import_account_period ON import (account_id, period_end) WHERE status = 'committed';
-- A file has one live import; discard it to import the file again.
CREATE UNIQUE INDEX import_one_live ON import (file_id) WHERE status <> 'discarded';

-- Staging: what the parser read, before the balance gate.
CREATE TABLE import_line (
    import_id     uuid     NOT NULL REFERENCES import (id) ON DELETE CASCADE,
    line_no       integer  NOT NULL,
    posted_on     date     NOT NULL,
    txn_on        date,
    amount_cents  bigint   NOT NULL,
    description   text     NOT NULL,
    cardholder    text     NOT NULL DEFAULT '', -- name or last 4 as printed
    category_hint text     NOT NULL DEFAULT '',
    kind_hint     text     CHECK (kind_hint IN ('spend', 'income', 'transfer', 'card_payment', 'refund', 'fee', 'interest')),
    PRIMARY KEY (import_id, line_no)
);

CREATE TABLE txn (
    id              uuid        PRIMARY KEY,
    household_id    uuid        NOT NULL REFERENCES household (id) ON DELETE CASCADE,
    account_id      uuid        NOT NULL REFERENCES account (id) ON DELETE CASCADE,
    import_id       uuid        NOT NULL REFERENCES import (id) ON DELETE CASCADE,
    fingerprint     text        NOT NULL,
    posted_on       date        NOT NULL,
    txn_on          date,
    amount_cents    bigint      NOT NULL,
    description     text        NOT NULL,
    merchant_id     uuid        NOT NULL REFERENCES merchant (id),
    kind            text        NOT NULL CHECK (kind IN ('spend', 'income', 'transfer', 'card_payment', 'refund', 'fee', 'interest')),
    kind_source     text        NOT NULL DEFAULT 'default' CHECK (kind_source IN ('default', 'statement', 'rule', 'link', 'user')),
    category_id     uuid        REFERENCES category (id) ON DELETE SET NULL,
    category_source text        CHECK (category_source IN ('rule', 'statement', 'llm', 'link', 'user')),
    person_id       uuid        REFERENCES person (id) ON DELETE SET NULL,
    person_source   text        CHECK (person_source IN ('cardholder', 'rule', 'primary', 'user')),
    rule_id         uuid        REFERENCES rule (id) ON DELETE SET NULL,
    category_hint   text        NOT NULL DEFAULT '',
    -- Why it waits in Review; NULL = nothing to do.
    review          text        CHECK (review IN ('new_merchant', 'unsure', 'person', 'money_in')),
    -- Set when the user acted on it (edit, accept, split): categorising never puts it back in Review.
    reviewed_at     timestamptz,
    note            text        NOT NULL DEFAULT '',
    created_at      timestamptz NOT NULL DEFAULT now(),
    updated_at      timestamptz NOT NULL DEFAULT now(),
    CONSTRAINT txn_fingerprint UNIQUE (household_id, fingerprint)
);
CREATE INDEX txn_household_date ON txn (household_id, posted_on DESC, id DESC);
CREATE INDEX txn_merchant ON txn (merchant_id, posted_on);
CREATE INDEX txn_account_date ON txn (account_id, posted_on);
CREATE INDEX txn_import ON txn (import_id);
CREATE INDEX txn_category ON txn (category_id);
CREATE INDEX txn_review ON txn (household_id) WHERE review IS NOT NULL;

-- Parts of one transaction. The service keeps sum(parts) = txn.amount_cents.
CREATE TABLE txn_split (
    id           uuid   PRIMARY KEY,
    txn_id       uuid   NOT NULL REFERENCES txn (id) ON DELETE CASCADE,
    amount_cents bigint NOT NULL,
    category_id  uuid   REFERENCES category (id) ON DELETE SET NULL,
    person_id    uuid   REFERENCES person (id) ON DELETE SET NULL,
    label        text   NOT NULL DEFAULT '',
    source       text   NOT NULL CHECK (source IN ('user', 'order'))
);
CREATE INDEX txn_split_txn ON txn_split (txn_id);

-- from is the later half: the refund, or the side that received the money.
CREATE TABLE txn_link (
    id           uuid        PRIMARY KEY,
    household_id uuid        NOT NULL REFERENCES household (id) ON DELETE CASCADE,
    from_txn     uuid        NOT NULL REFERENCES txn (id) ON DELETE CASCADE,
    to_txn       uuid        NOT NULL REFERENCES txn (id) ON DELETE CASCADE,
    kind         text        NOT NULL CHECK (kind IN ('refund', 'transfer', 'card_payment')),
    status       text        NOT NULL CHECK (status IN ('auto', 'suggested', 'confirmed', 'rejected')),
    created_at   timestamptz NOT NULL DEFAULT now(),
    CONSTRAINT txn_link_pair UNIQUE (from_txn, to_txn),
    CONSTRAINT txn_link_two CHECK (from_txn <> to_txn)
);
CREATE INDEX txn_link_to ON txn_link (to_txn);
CREATE UNIQUE INDEX txn_link_one_live ON txn_link (from_txn) WHERE status IN ('auto', 'confirmed');

-- What every total is computed from: one row per unsplit transaction, or per
-- split. flow: 'in' counts as income, 'out' as spending (refunds are positive
-- 'out' rows, so they net), 'none' is money moving between own accounts.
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

-- One row per LLM request: usage, cost control and failures. Never the text.
CREATE TABLE llm_call (
    id            bigint      GENERATED ALWAYS AS IDENTITY PRIMARY KEY,
    time          timestamptz NOT NULL DEFAULT now(),
    provider      text        NOT NULL,
    model         text        NOT NULL,
    purpose       text        NOT NULL,
    items         integer     NOT NULL DEFAULT 0,
    input_tokens  integer     NOT NULL DEFAULT 0,
    output_tokens integer     NOT NULL DEFAULT 0,
    duration_ms   integer     NOT NULL DEFAULT 0,
    error         text        NOT NULL DEFAULT '' -- short code, '' = ok
);
CREATE INDEX llm_call_time ON llm_call (time);

-- +goose Down
DROP TABLE llm_call;
DROP VIEW txn_part;
DROP TABLE txn_link;
DROP TABLE txn_split;
DROP TABLE txn;
DROP TABLE import_line;
DROP TABLE import;
DROP TABLE statement_file;
DROP TABLE rule;
DROP TABLE household_seed;
DROP TABLE merchant;
DROP TABLE category;
DROP TABLE account_holder;
DROP TABLE account;

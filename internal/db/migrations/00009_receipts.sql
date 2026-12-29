-- +goose Up
-- Store receipts: an uploaded photo or PDF, the items read from it, and which
-- category the household puts each shop's items in. A receipt that is accepted
-- becomes an online_order (source 'receipt') with one line per category, so
-- matching and splitting a charge work as they do for orders. Expand-only: the
-- previous release ignores the new tables and columns, and treats a receipt's
-- order like any other.

ALTER TABLE online_order DROP CONSTRAINT online_order_source_check;
ALTER TABLE online_order ADD CONSTRAINT online_order_source_check
    CHECK (source IN ('amazon_export', 'email', 'manual', 'receipt'));
-- Money came back: it explains a refund on the card, not a charge.
ALTER TABLE online_order ADD COLUMN refund boolean NOT NULL DEFAULT false;

CREATE TABLE receipt (
    id             uuid        PRIMARY KEY,
    household_id   uuid        NOT NULL REFERENCES household (id) ON DELETE CASCADE,
    sha256         text        NOT NULL CHECK (sha256 ~ '^[0-9a-f]{64}$'), -- also the blob ref of the upload
    page_ref       text        CHECK (page_ref ~ '^[0-9a-f]{64}$'),        -- blob ref of the cleaned page (JPEG)
    uploaded_by    uuid        REFERENCES app_user (id) ON DELETE SET NULL,
    -- reading: queued or being read. check: a person has to look. done: accepted. failed: see problem.
    status         text        NOT NULL DEFAULT 'reading' CHECK (status IN ('reading', 'check', 'done', 'failed')),
    problem        text        NOT NULL DEFAULT '' CHECK (problem IN ('', 'unreadable', 'unavailable')),
    merchant       text        NOT NULL DEFAULT '',
    purchased_on   date,                                -- NULL: not found on the receipt
    tax_cents      bigint      NOT NULL DEFAULT 0 CHECK (tax_cents >= 0),
    total_cents    bigint      NOT NULL DEFAULT 0 CHECK (total_cents >= 0),
    tax_by_code    jsonb       NOT NULL DEFAULT '{}',   -- {"G": 712}: tax charged under each printed letter
    refund         boolean     NOT NULL DEFAULT false,
    txn_id         uuid        REFERENCES txn (id) ON DELETE SET NULL,          -- the charge it was added to, if any
    order_id       uuid        REFERENCES online_order (id) ON DELETE SET NULL, -- set once accepted
    created_at     timestamptz NOT NULL DEFAULT now(),
    CONSTRAINT receipt_file UNIQUE (household_id, sha256)
);
CREATE INDEX receipt_recent ON receipt (household_id, created_at DESC);
CREATE INDEX receipt_order ON receipt (order_id);
CREATE INDEX receipt_txn ON receipt (txn_id);

-- price_cents is before discount_cents and before tax; tax_cents is this item's share of the tax.
CREATE TABLE receipt_item (
    id              uuid    PRIMARY KEY,
    receipt_id      uuid    NOT NULL REFERENCES receipt (id) ON DELETE CASCADE,
    position        integer NOT NULL,
    code            text    NOT NULL DEFAULT '',        -- the shop's item number
    name            text    NOT NULL,
    quantity        integer NOT NULL DEFAULT 1 CHECK (quantity > 0),
    price_cents     bigint  NOT NULL,                   -- negative: returned
    discount_cents  bigint  NOT NULL DEFAULT 0,         -- instant savings, to take off price_cents
    tax_code        text    NOT NULL DEFAULT '',
    tax_cents       bigint  NOT NULL DEFAULT 0,
    unsure          boolean NOT NULL DEFAULT false,     -- the reading is in doubt
    top             real    NOT NULL DEFAULT 0,         -- place on the page, fractions of its height
    bottom          real    NOT NULL DEFAULT 0,
    category_id     uuid    REFERENCES category (id) ON DELETE SET NULL,
    category_source text    NOT NULL DEFAULT '' CHECK (category_source IN ('', 'learned', 'guess', 'user')),
    CONSTRAINT receipt_item_pos UNIQUE (receipt_id, position)
);

-- What the household said an item is. item_key: '#<item number>' or the name in letters only.
CREATE TABLE receipt_item_category (
    household_id uuid        NOT NULL REFERENCES household (id) ON DELETE CASCADE,
    shop         text        NOT NULL,
    item_key     text        NOT NULL,
    category_id  uuid        NOT NULL REFERENCES category (id) ON DELETE CASCADE,
    updated_at   timestamptz NOT NULL DEFAULT now(),
    PRIMARY KEY (household_id, shop, item_key)
);
CREATE INDEX receipt_item_category_category ON receipt_item_category (category_id);

-- +goose Down
DROP TABLE receipt_item_category;
DROP TABLE receipt_item;
DROP TABLE receipt;
-- The parts receipts wrote stay on their charges as ordinary order parts.
DELETE FROM online_order WHERE source = 'receipt';
ALTER TABLE online_order DROP COLUMN refund;
ALTER TABLE online_order DROP CONSTRAINT online_order_source_check;
ALTER TABLE online_order ADD CONSTRAINT online_order_source_check
    CHECK (source IN ('amazon_export', 'email', 'manual'));

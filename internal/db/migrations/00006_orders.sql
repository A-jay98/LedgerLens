-- Online orders from any shop, and how they explain card charges. Replaces the
-- amazon_* tables of architecture v1. Additive only.

-- +goose Up

CREATE TABLE online_order (
    id           uuid        PRIMARY KEY,
    household_id uuid        NOT NULL REFERENCES household (id) ON DELETE CASCADE,
    source       text        NOT NULL CHECK (source IN ('amazon_export', 'email', 'manual')),
    merchant     text        NOT NULL,           -- 'Amazon.ca'
    order_ref    text        NOT NULL,           -- the shop's order number
    ordered_on   date        NOT NULL,
    total_cents  bigint      NOT NULL CHECK (total_cents >= 0),
    payment_hint text        NOT NULL DEFAULT '', -- e.g. 'Visa 1234'
    created_at   timestamptz NOT NULL DEFAULT now(),
    CONSTRAINT online_order_ref UNIQUE (household_id, merchant, order_ref)
);
CREATE INDEX online_order_date ON online_order (household_id, ordered_on);

-- shipment groups items charged together (one order can be several charges).
CREATE TABLE online_order_item (
    id           uuid    PRIMARY KEY,
    order_id     uuid    NOT NULL REFERENCES online_order (id) ON DELETE CASCADE,
    position     integer NOT NULL,
    name         text    NOT NULL,
    quantity     integer NOT NULL DEFAULT 1 CHECK (quantity > 0),
    total_cents  bigint  NOT NULL,               -- quantity x price, tax included
    shipment     text    NOT NULL DEFAULT '',
    shipped_on   date,
    category_id  uuid    REFERENCES category (id) ON DELETE SET NULL,
    CONSTRAINT online_order_item_pos UNIQUE (order_id, position)
);

-- A charge explained by an order (or one shipment of it).
CREATE TABLE order_match (
    id           uuid        PRIMARY KEY,
    household_id uuid        NOT NULL REFERENCES household (id) ON DELETE CASCADE,
    txn_id       uuid        NOT NULL REFERENCES txn (id) ON DELETE CASCADE,
    order_id     uuid        NOT NULL REFERENCES online_order (id) ON DELETE CASCADE,
    shipment     text        NOT NULL DEFAULT '',
    source       text        NOT NULL CHECK (source IN ('auto', 'mcp', 'user')),
    status       text        NOT NULL CHECK (status IN ('suggested', 'confirmed', 'rejected')),
    created_at   timestamptz NOT NULL DEFAULT now(),
    CONSTRAINT order_match_pair UNIQUE (txn_id, order_id, shipment)
);
CREATE UNIQUE INDEX order_match_one_confirmed ON order_match (txn_id) WHERE status = 'confirmed';
CREATE INDEX order_match_order ON order_match (order_id);

-- +goose Down
DROP TABLE order_match;
DROP TABLE online_order_item;
DROP TABLE online_order;

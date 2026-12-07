BEGIN;

CREATE TABLE IF NOT EXISTS orders (
    id bigint GENERATED ALWAYS AS IDENTITY PRIMARY KEY,
    customer text NOT NULL DEFAULT '',
    status text NOT NULL CHECK (status IN ('new', 'processing', 'completed', 'cancelled')),
    total_price bigint NOT NULL CHECK (total_price > 0),
    created_at timestamptz NOT NULL
);

CREATE TABLE IF NOT EXISTS order_items (
    order_id bigint NOT NULL REFERENCES orders (id) ON DELETE CASCADE,
    position integer NOT NULL CHECK (position > 0),
    name text NOT NULL CHECK (btrim(name) <> ''),
    quantity bigint NOT NULL CHECK (quantity > 0),
    price bigint NOT NULL CHECK (price > 0),
    PRIMARY KEY (order_id, position)
);

CREATE TABLE IF NOT EXISTS order_status_history (
    id bigint GENERATED ALWAYS AS IDENTITY PRIMARY KEY,
    order_id bigint NOT NULL REFERENCES orders (id) ON DELETE CASCADE,
    status text NOT NULL CHECK (status IN ('new', 'processing', 'completed', 'cancelled')),
    changed_at timestamptz NOT NULL
);

CREATE INDEX IF NOT EXISTS order_status_history_order_id_id
    ON order_status_history (order_id, id);

COMMIT;

CREATE TABLE IF NOT EXISTS inventory_state (
    singleton boolean PRIMARY KEY DEFAULT true CHECK (singleton),
    version bigint NOT NULL DEFAULT 0 CHECK (version >= 0),
    dataset_id text,
    dataset jsonb,
    CHECK ((dataset_id IS NULL) = (dataset IS NULL))
);

INSERT INTO inventory_state (singleton) VALUES (true)
ON CONFLICT (singleton) DO NOTHING;

CREATE TABLE IF NOT EXISTS inventory_operation (
    operation_id text PRIMARY KEY,
    fingerprint text NOT NULL,
    status smallint NOT NULL,
    headers jsonb NOT NULL,
    body bytea NOT NULL,
    created_at timestamptz NOT NULL DEFAULT now()
);

CREATE INDEX IF NOT EXISTS inventory_operation_created ON inventory_operation(created_at);

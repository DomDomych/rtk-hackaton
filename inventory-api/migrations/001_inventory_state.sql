CREATE TABLE IF NOT EXISTS inventory_state (
    singleton boolean PRIMARY KEY DEFAULT true CHECK (singleton),
    version bigint NOT NULL DEFAULT 0 CHECK (version >= 0),
    dataset_id text,
    dataset jsonb,
    CHECK ((dataset_id IS NULL) = (dataset IS NULL))
);

INSERT INTO inventory_state (singleton) VALUES (true)
ON CONFLICT (singleton) DO NOTHING;

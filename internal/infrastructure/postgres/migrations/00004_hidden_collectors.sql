-- +goose Up
-- The collectors whose addresses and geo objects lookups leave out. A table of
-- its own rather than a column of collectors: the read-only caches need it,
-- and collectors stays at the cloud because of its settings.
CREATE TABLE hidden_collectors (
    collector_id text PRIMARY KEY REFERENCES collectors (id) ON DELETE CASCADE
);

-- +goose Down
DROP TABLE hidden_collectors;

-- +goose Up
-- Remote irelay nodes the master can run tasks on. The fingerprint is the pinned SHA-256 of the node certificate;
-- a disabled node is kept (revoked) but never dialed.
CREATE TABLE relay_nodes (
    id TEXT NOT NULL PRIMARY KEY,
    name TEXT NOT NULL UNIQUE,
    address TEXT NOT NULL UNIQUE,
    fingerprint TEXT NOT NULL,
    enabled INTEGER NOT NULL DEFAULT 1,
    created_at TEXT NOT NULL
);

-- +goose Down
DROP TABLE relay_nodes;

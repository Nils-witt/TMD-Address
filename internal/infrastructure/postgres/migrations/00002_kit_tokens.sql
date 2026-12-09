-- +goose Up
-- The API tokens move to tmd-kit (unification plan §4.1, D40): the asv_
-- tokens stop working and are dropped, not carried over, and users issue new
-- ones. tmd-kit's migrations (tokens.Migrate, run right after these) then
-- create api_tokens, mcp_tokens and mcp_token_scopes, so the old table must
-- be gone first.
DROP TABLE api_tokens;

-- +goose Down
-- Back to the old token table as the baseline created it, empty: the tokens
-- issued since are gone, and the old ones were dropped for good. tmd-kit's
-- tables go with their version table, so that tokens.Migrate creates them
-- afresh after the next Up.
DROP TABLE mcp_token_scopes;
DROP TABLE mcp_tokens;
DROP TABLE api_tokens;
DROP TABLE tmd_kit_tokens_goose_db_version;

CREATE TABLE api_tokens (
    id uuid PRIMARY KEY DEFAULT gen_random_uuid(),
    name text NOT NULL,
    owner_sub text NOT NULL,
    owner_name text NOT NULL,
    token_hash bytea NOT NULL,
    prefix text NOT NULL,
    created_at timestamp with time zone NOT NULL,
    expires_at timestamp with time zone,
    last_used_at timestamp with time zone
);

CREATE UNIQUE INDEX idx_api_tokens_token_hash ON api_tokens (token_hash);
CREATE INDEX idx_api_tokens_owner_sub ON api_tokens (owner_sub);

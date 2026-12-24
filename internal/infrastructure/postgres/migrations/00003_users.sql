-- +goose Up
-- Who signed in with a full-access token, as the newest one described them, so
-- that a client certificate finds its user. The names are not unique: the
-- provider decides who has which.
CREATE TABLE users (
    subject text PRIMARY KEY,
    username text NOT NULL,
    email text NOT NULL,
    name text NOT NULL,
    groups text[] NOT NULL,
    -- When that token was issued.
    signed_in_at timestamptz NOT NULL,
    -- When the directory disabled the user, until they get a newer token.
    disabled_at timestamptz
);

CREATE INDEX idx_users_username ON users (lower(username));
CREATE INDEX idx_users_email ON users (lower(email));

-- +goose Down
DROP TABLE users;

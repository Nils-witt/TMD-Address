package store

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"errors"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
)

// APITokenPrefix starts every API token, so the auth middleware can tell one
// from an OIDC JWT without a database lookup.
const APITokenPrefix = "asv_"

// apiTokenDisplayLen is how many leading characters of a token are kept in
// clear, enough for the owner to recognise it in a list.
const apiTokenDisplayLen = len(APITokenPrefix) + 8

// lastUsedGranularity bounds how often a token's last_used_at is written, so
// a busy client doesn't turn every read into a write.
const lastUsedGranularity = time.Minute

// APIToken is a long-lived bearer token owned by an OIDC user, for scripts and
// other clients that can't sign in interactively. Only a SHA-256 hash of the
// secret is stored; the secret itself is shown once, when it is created.
type APIToken struct {
	ID         uuid.UUID  `json:"id"`
	Name       string     `json:"name"`
	OwnerSub   string     `json:"-"`
	OwnerName  string     `json:"-"`
	TokenHash  []byte     `json:"-"`
	Prefix     string     `json:"prefix"`
	CreatedAt  time.Time  `json:"createdAt"`
	ExpiresAt  *time.Time `json:"expiresAt"`
	LastUsedAt *time.Time `json:"lastUsedAt"`
}

// Expired reports whether t has an expiry at or before now.
func (t APIToken) Expired(now time.Time) bool {
	return t.ExpiresAt != nil && !now.Before(*t.ExpiresAt)
}

// ErrInvalidAPIToken is returned when a presented token is unknown or expired.
var ErrInvalidAPIToken = errors.New("invalid or expired API token")

// apiTokenColumns lists the columns of an APIToken, for SELECT and
// RETURNING.
const apiTokenColumns = "id, name, owner_sub, owner_name, token_hash, prefix, created_at, expires_at, last_used_at" //nolint:gosec // column names, not a credential

// APITokenStore reads and writes API tokens.
type APITokenStore struct {
	db *pgxpool.Pool
}

// NewAPITokenStore returns an APITokenStore backed by db.
func NewAPITokenStore(db *pgxpool.Pool) *APITokenStore {
	return &APITokenStore{db: db}
}

// Create generates a new token for the given owner and stores its hash. It
// returns the stored token and the secret, which can't be recovered later.
func (st *APITokenStore) Create(ctx context.Context, ownerSub, ownerName, name string, expiresAt *time.Time) (APIToken, string, error) {
	secret, err := newAPITokenSecret()
	if err != nil {
		return APIToken{}, "", err
	}

	t := APIToken{
		Name:      name,
		OwnerSub:  ownerSub,
		OwnerName: ownerName,
		TokenHash: hashAPIToken(secret),
		Prefix:    secret[:apiTokenDisplayLen],
		CreatedAt: time.Now().UTC(),
		ExpiresAt: expiresAt,
	}

	t, err = insertAPIToken(ctx, st.db, t)
	if err != nil {
		return APIToken{}, "", err
	}

	return t, secret, nil
}

// insertAPIToken stores t and returns it with its generated ID.
func insertAPIToken(ctx context.Context, q querier, t APIToken) (APIToken, error) {
	return queryOne[APIToken](ctx, q, `INSERT INTO api_tokens
		(name, owner_sub, owner_name, token_hash, prefix, created_at, expires_at)
		VALUES ($1, $2, $3, $4, $5, $6, $7) RETURNING `+apiTokenColumns,
		t.Name, t.OwnerSub, t.OwnerName, t.TokenHash, t.Prefix, t.CreatedAt, t.ExpiresAt)
}

// List returns the tokens of ownerSub, newest first.
func (st *APITokenStore) List(ctx context.Context, ownerSub string) ([]APIToken, error) {
	return queryAll[APIToken](ctx, st.db,
		"SELECT "+apiTokenColumns+" FROM api_tokens WHERE owner_sub = $1 ORDER BY created_at DESC", ownerSub)
}

// Delete removes the token with the given ID if it belongs to ownerSub. It
// returns ErrNotFound otherwise, so one user can't probe another's token IDs.
func (st *APITokenStore) Delete(ctx context.Context, ownerSub string, id uuid.UUID) error {
	return execOne(ctx, st.db, "DELETE FROM api_tokens WHERE id = $1 AND owner_sub = $2", id, ownerSub)
}

// Authenticate returns the stored token matching secret, or
// ErrInvalidAPIToken if there is none or it has expired. It records the use
// at most once per lastUsedGranularity.
func (st *APITokenStore) Authenticate(ctx context.Context, secret string) (APIToken, error) {
	if !strings.HasPrefix(secret, APITokenPrefix) {
		return APIToken{}, ErrInvalidAPIToken
	}

	t, err := queryOne[APIToken](ctx, st.db, "SELECT "+apiTokenColumns+" FROM api_tokens WHERE token_hash = $1",
		hashAPIToken(secret))
	if errors.Is(err, ErrNotFound) {
		return APIToken{}, ErrInvalidAPIToken
	}

	if err != nil {
		return APIToken{}, err
	}

	now := time.Now().UTC()
	if t.Expired(now) {
		return APIToken{}, ErrInvalidAPIToken
	}

	if t.LastUsedAt == nil || now.Sub(*t.LastUsedAt) >= lastUsedGranularity {
		// Bookkeeping only: a failed write must not reject a valid token.
		if _, err := st.db.Exec(ctx, "UPDATE api_tokens SET last_used_at = $1 WHERE id = $2", now, t.ID); err == nil {
			t.LastUsedAt = &now
		}
	}

	return t, nil
}

// ServiceOwnerPrefix starts the owner subject of the tokens issued to other
// services over service discovery, so they can't collide with an OIDC sub.
const ServiceOwnerPrefix = "service:"

// serviceTokenNamePrefix starts the name of a service token; the rest is the
// requesting instance.
const serviceTokenNamePrefix = "auto:"

// ReplaceServiceToken issues a token to instance of the service client,
// owned by the service account ServiceOwnerPrefix+client, and deletes the
// tokens issued to that instance before. It returns the stored token and its
// secret.
func (st *APITokenStore) ReplaceServiceToken(ctx context.Context, client, instance string, ttl time.Duration) (APIToken, string, error) {
	if client == "" || instance == "" {
		return APIToken{}, "", errors.New("client and instance are required")
	}

	secret, err := newAPITokenSecret()
	if err != nil {
		return APIToken{}, "", err
	}

	now := time.Now().UTC()
	t := APIToken{
		Name:      serviceTokenNamePrefix + instance,
		OwnerSub:  ServiceOwnerPrefix + client,
		OwnerName: client + " (automatic)",
		TokenHash: hashAPIToken(secret),
		Prefix:    secret[:apiTokenDisplayLen],
		CreatedAt: now,
	}

	if ttl > 0 {
		expires := now.Add(ttl)
		t.ExpiresAt = &expires
	}

	err = pgx.BeginFunc(ctx, st.db, func(tx pgx.Tx) error {
		if _, err := tx.Exec(ctx, "DELETE FROM api_tokens WHERE owner_sub = $1 AND name = $2", t.OwnerSub, t.Name); err != nil {
			return err
		}

		t, err = insertAPIToken(ctx, tx, t)

		return err
	})
	if err != nil {
		return APIToken{}, "", err
	}

	return t, secret, nil
}

func newAPITokenSecret() (string, error) {
	b := make([]byte, 32)
	if _, err := rand.Read(b); err != nil {
		return "", err
	}

	return APITokenPrefix + base64.RawURLEncoding.EncodeToString(b), nil
}

// hashAPIToken hashes a token secret for storage and lookup. The secret has
// 256 bits of entropy, so a fast unsalted hash is enough: there is nothing to
// brute-force.
func hashAPIToken(secret string) []byte {
	sum := sha256.Sum256([]byte(secret))
	return sum[:]
}

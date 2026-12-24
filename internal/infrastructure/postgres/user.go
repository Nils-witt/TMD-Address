package postgres

import (
	"context"
	"fmt"
	"sync"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"

	"nilswitt.dev/tmd-kit/userbus"

	"nilswitt.dev/tmd-address/internal/domain"
)

// UserStore keeps the users who signed in, for the client certificates that
// name them.
type UserStore struct {
	db *pgxpool.Pool

	mu sync.Mutex
	// recorded is when the newest token RecordSignIn stored was issued, by
	// subject, so that only a user's first request with a token writes.
	recorded map[string]time.Time
}

var _ userbus.UserDisabler = (*UserStore)(nil)

// NewUserStore returns a UserStore backed by db.
func NewUserStore(db *pgxpool.Pool) *UserStore {
	return &UserStore{db: db, recorded: make(map[string]time.Time)}
}

// RecordSignIn stores u as their access token describes them, unless a newer
// token did already. A token issued after the user was disabled enables them
// again. A token that doesn't say whose it is, or since when, records nothing.
func (s *UserStore) RecordSignIn(ctx context.Context, u domain.User) error {
	if u.Subject == "" || u.SignedInAt.IsZero() || s.isRecorded(u) {
		return nil
	}

	groups := u.Groups
	if groups == nil {
		groups = []string{}
	}

	_, err := s.db.Exec(ctx, `
		INSERT INTO users (subject, username, email, name, groups, signed_in_at) VALUES ($1, $2, $3, $4, $5, $6)
		ON CONFLICT (subject) DO UPDATE SET
			username = EXCLUDED.username, email = EXCLUDED.email, name = EXCLUDED.name, groups = EXCLUDED.groups,
			signed_in_at = EXCLUDED.signed_in_at,
			disabled_at = CASE WHEN users.disabled_at < EXCLUDED.signed_in_at THEN NULL ELSE users.disabled_at END
		WHERE users.signed_in_at < EXCLUDED.signed_in_at`,
		u.Subject, u.Username, u.Email, u.Name, groups, u.SignedInAt)
	if err != nil {
		return fmt.Errorf("record a sign-in: %w", err)
	}

	s.mu.Lock()
	defer s.mu.Unlock()

	if s.recorded[u.Subject].Before(u.SignedInAt) {
		s.recorded[u.Subject] = u.SignedInAt
	}

	return nil
}

func (s *UserStore) isRecorded(u domain.User) bool {
	s.mu.Lock()
	defer s.mu.Unlock()

	return !s.recorded[u.Subject].Before(u.SignedInAt)
}

// FindByUsername returns the enabled user called username, ignoring case, or
// domain.ErrNotFound. A name several users have belongs to none of them.
func (s *UserStore) FindByUsername(ctx context.Context, username string) (domain.User, error) {
	return s.find(ctx, "username <> '' AND lower(username) = lower($1)", username)
}

// FindByEmail is FindByUsername for the email address.
func (s *UserStore) FindByEmail(ctx context.Context, email string) (domain.User, error) {
	return s.find(ctx, "email <> '' AND lower(email) = lower($1)", email)
}

// find looks name up by condition, a constant of the callers.
func (s *UserStore) find(ctx context.Context, condition, name string) (domain.User, error) {
	users, err := queryAll[domain.User](ctx, s.db, `SELECT subject, username, email, name, groups, signed_in_at
		FROM users WHERE disabled_at IS NULL AND `+condition+` LIMIT 2`, name)
	if err != nil {
		return domain.User{}, fmt.Errorf("find a user: %w", err)
	}

	if len(users) != 1 {
		return domain.User{}, domain.ErrNotFound
	}

	return users[0], nil
}

// DisableUser implements userbus.UserDisabler. A subject who never signed in is
// stored too, without a name, so that a token from before doesn't enable them.
func (s *UserStore) DisableUser(ctx context.Context, subject string, at time.Time) error {
	_, err := s.db.Exec(ctx, `
		INSERT INTO users (subject, username, email, name, groups, signed_in_at, disabled_at)
		VALUES ($1, '', '', '', '{}', to_timestamp(0), $2)
		ON CONFLICT (subject) DO UPDATE SET disabled_at = EXCLUDED.disabled_at`, subject, at)
	if err != nil {
		return fmt.Errorf("disable a user: %w", err)
	}

	return nil
}

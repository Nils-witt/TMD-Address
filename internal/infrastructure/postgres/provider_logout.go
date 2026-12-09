package postgres

import (
	"context"
	"fmt"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"

	"nilswitt.dev/tmd-kit/logout"
)

// ProviderLogout is a sign-out at the OpenID provider, received by this
// service or announced by another one over the message broker. Rows expire
// (logout.Service prunes them). AnnouncedAt nil marks a logout this service
// received and has still to announce: the table is also the outbox.
type ProviderLogout struct {
	ID          string
	Issuer      string
	Subject     string
	SID         string
	IssuedAt    time.Time
	Origin      string
	ReceivedAt  time.Time
	AnnouncedAt *time.Time
}

func (p ProviderLogout) logout() logout.Logout {
	return logout.Logout{ID: p.ID, Issuer: p.Issuer, Subject: p.Subject, SID: p.SID, IssuedAt: p.IssuedAt, Origin: p.Origin}
}

// ProviderLogoutStore reads and writes provider logouts.
type ProviderLogoutStore struct {
	db *pgxpool.Pool
}

var _ logout.Store = (*ProviderLogoutStore)(nil)

// NewProviderLogoutStore returns a ProviderLogoutStore backed by db.
func NewProviderLogoutStore(db *pgxpool.Pool) *ProviderLogoutStore {
	return &ProviderLogoutStore{db: db}
}

// Add stores l unless its ID is known; announce leaves it to be
// announced. It reports whether l was new.
func (s *ProviderLogoutStore) Add(ctx context.Context, l logout.Logout, announce bool) (bool, error) {
	receivedAt := time.Now()

	var announcedAt *time.Time
	if !announce {
		announcedAt = &receivedAt
	}

	tag, err := s.db.Exec(ctx, `INSERT INTO provider_logouts
		(id, issuer, subject, sid, issued_at, origin, received_at, announced_at)
		VALUES ($1, $2, $3, $4, $5, $6, $7, $8) ON CONFLICT DO NOTHING`,
		l.ID, l.Issuer, l.Subject, l.SID, l.IssuedAt, l.Origin, receivedAt, announcedAt)
	if err != nil {
		return false, fmt.Errorf("store provider logout: %w", err)
	}

	return tag.RowsAffected() == 1, nil
}

// Since returns the logouts issued after t.
func (s *ProviderLogoutStore) Since(ctx context.Context, t time.Time) ([]logout.Logout, error) {
	return s.find(ctx, "WHERE issued_at > $1", t)
}

// Unannounced returns the logouts still to announce, oldest
// first.
func (s *ProviderLogoutStore) Unannounced(ctx context.Context) ([]logout.Logout, error) {
	return s.find(ctx, "WHERE announced_at IS NULL ORDER BY received_at")
}

func (s *ProviderLogoutStore) find(ctx context.Context, where string, args ...any) ([]logout.Logout, error) {
	rows, err := queryAll[ProviderLogout](ctx, s.db, `SELECT id, issuer, subject, sid, issued_at, origin, received_at,
		announced_at FROM provider_logouts `+where, args...)
	if err != nil {
		return nil, fmt.Errorf("list provider logouts: %w", err)
	}

	out := make([]logout.Logout, 0, len(rows))
	for _, r := range rows {
		out = append(out, r.logout())
	}

	return out, nil
}

// MarkAnnounced records that the logout id was announced.
func (s *ProviderLogoutStore) MarkAnnounced(ctx context.Context, id string) error {
	_, err := s.db.Exec(ctx, "UPDATE provider_logouts SET announced_at = $1 WHERE id = $2 AND announced_at IS NULL",
		time.Now(), id)
	if err != nil {
		return fmt.Errorf("mark provider logout announced: %w", err)
	}

	return nil
}

// DeleteBefore forgets the logouts issued before t.
func (s *ProviderLogoutStore) DeleteBefore(ctx context.Context, t time.Time) error {
	if _, err := s.db.Exec(ctx, "DELETE FROM provider_logouts WHERE issued_at < $1", t); err != nil {
		return fmt.Errorf("delete expired provider logouts: %w", err)
	}

	return nil
}

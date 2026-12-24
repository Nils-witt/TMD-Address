package postgres_test

import (
	"errors"
	"slices"
	"testing"
	"time"

	"nilswitt.dev/tmd-address/internal/domain"
	"nilswitt.dev/tmd-address/internal/infrastructure/postgres"
	"nilswitt.dev/tmd-address/internal/infrastructure/postgres/postgrestest"
)

func TestUserStore(t *testing.T) {
	t.Parallel()

	db := postgrestest.OpenIsolated(t)
	ctx := t.Context()
	now := time.Now().UTC().Truncate(time.Second)

	// A fresh store each time, as another instance has: none remembers what
	// was recorded.
	record := func(u domain.User) {
		t.Helper()

		if err := postgres.NewUserStore(db).RecordSignIn(ctx, u); err != nil {
			t.Fatal(err)
		}
	}
	s := postgres.NewUserStore(db)
	check := func(step, username, want string) {
		t.Helper()

		u, err := s.FindByUsername(ctx, username)
		if u.Subject != want || errors.Is(err, domain.ErrNotFound) != (want == "") {
			t.Errorf("%s: FindByUsername(%q) = %q, %v, want %q", step, username, u.Subject, err, want)
		}
	}

	alice := domain.User{Subject: "a", Username: "Alice", Email: "Alice@example.com", Name: "Alice A", Groups: []string{"admins"}, SignedInAt: now}

	check("before the first sign-in", "alice", "")
	record(alice)
	check("another case", "aLICE", "a")
	check("the email is no username", "alice@example.com", "")
	check("empty", "", "")

	if u, err := s.FindByEmail(ctx, "alice@EXAMPLE.com"); err != nil || u.Subject != "a" || !slices.Equal(u.Groups, alice.Groups) {
		t.Errorf("FindByEmail = %+v, %v", u, err)
	}

	older := alice
	older.Groups, older.SignedInAt = nil, now.Add(-time.Minute)
	record(older)

	if u, _ := s.FindByUsername(ctx, "alice"); !slices.Equal(u.Groups, alice.Groups) {
		t.Errorf("an older token changed the groups to %q", u.Groups)
	}

	record(domain.User{Subject: "b", Username: "alice", SignedInAt: now})
	check("shared by two users", "alice", "")
	record(domain.User{Subject: "b", Username: "bob", SignedInAt: now.Add(time.Second)})
	check("no longer shared", "alice", "a")

	record(domain.User{Username: "nosub", SignedInAt: now})
	record(domain.User{Subject: "n", Username: "noiat"})
	check("no subject", "nosub", "")
	check("no issue time", "noiat", "")
}

func TestUserStore_DisableUser(t *testing.T) {
	t.Parallel()

	s := postgres.NewUserStore(postgrestest.OpenIsolated(t))
	ctx := t.Context()
	at := time.Now().UTC().Truncate(time.Second)

	for _, subject := range []string{"known", "unknown"} {
		signIn := func(issuedAt time.Time, isFound bool) {
			t.Helper()

			if err := s.RecordSignIn(ctx, domain.User{Subject: subject, Username: subject, SignedInAt: issuedAt}); err != nil {
				t.Fatal(err)
			}

			if _, err := s.FindByUsername(ctx, subject); (err == nil) != isFound {
				t.Errorf("%s, token of %s: err = %v, want found %v", subject, issuedAt, err, isFound)
			}
		}

		if subject == "known" {
			signIn(at.Add(-time.Hour), true)
		}

		if err := s.DisableUser(ctx, subject, at); err != nil {
			t.Fatal(err)
		}

		signIn(at.Add(-time.Minute), false)
		signIn(at, false)
		signIn(at.Add(time.Minute), true)
	}
}

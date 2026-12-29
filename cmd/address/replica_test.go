package main

import (
	"context"
	"crypto/rsa"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"

	"nilswitt.dev/tmd-address/internal/config"
	"nilswitt.dev/tmd-address/internal/domain"
	"nilswitt.dev/tmd-address/internal/infrastructure/postgres"
	"nilswitt.dev/tmd-address/internal/infrastructure/postgres/postgrestest"
	"nilswitt.dev/tmd-kit/instance"
	"nilswitt.dev/tmd-kit/replica"
	"nilswitt.dev/tmd-kit/serverid"
	"nilswitt.dev/tmd-kit/serverkey"
)

const syncTimeout = 20 * time.Second

// testStack is the part of a stack this server needs: the API's keys and its
// list of caches.
type testStack struct {
	cfg        instance.Config
	id, public string
}

func newTestStack(t *testing.T, role instance.Role, caches func() []replica.Instance) testStack {
	t.Helper()

	keys := t.TempDir()

	id, _, err := serverid.EnsureServerUUID(keys)
	if err != nil {
		t.Fatal(err)
	}

	key, err := serverkey.EnsureLoadPrivateKey(keys)
	if err != nil {
		t.Fatal(err)
	}

	public, err := serverkey.PublicKeyPEM(key)
	if err != nil {
		t.Fatal(err)
	}

	api, err := replica.NewHandler(nil, replica.HandlerOptions{
		ID:        id.String(),
		PublicKey: func(context.Context, string) (*rsa.PublicKey, error) { return nil, nil }, //nolint:nilnil // unknown
		Directory: &replica.Directory{Key: key, Instances: func(context.Context) ([]replica.Instance, error) { return caches(), nil }},
	})
	if err != nil {
		t.Fatal(err)
	}

	srv := httptest.NewServer(http.StripPrefix(instance.Path, api))
	t.Cleanup(srv.Close)

	return testStack{
		cfg: instance.Config{Role: role, KeysDir: keys, APIURL: srv.URL, AllowHTTP: true},
		id:  id.String(), public: public,
	}
}

func startNode(t *testing.T, name string, cfg instance.Config) (*pgxpool.Pool, *instance.Node, logouts) {
	t.Helper()

	db := postgrestest.OpenOwn(t, name)
	l := newLogouts(db, nil, &config.Config{Instance: cfg, Logout: config.Logout{Retention: 24 * time.Hour}}, name)

	node, err := openNode(t.Context(), db, cfg, applyLogouts(l.Service))
	if err != nil {
		t.Fatal(err)
	}

	ctx, cancel := context.WithCancel(t.Context())
	done := make(chan struct{})

	go func() { defer close(done); node.Run(ctx) }()

	t.Cleanup(func() { cancel(); <-done })

	return db, node, l
}

func eventually(t *testing.T, what string, ok func() bool) {
	t.Helper()

	for deadline := time.Now().Add(syncTimeout); !ok(); time.Sleep(20 * time.Millisecond) {
		if time.Now().After(deadline) {
			t.Fatalf("waited in vain for %s", what)
		}
	}
}

func TestCache_FollowsTheCloud(t *testing.T) {
	t.Parallel()

	if os.Getenv("TEST_DATABASE_URL") == "" {
		t.Skip("TEST_DATABASE_URL not set")
	}

	var cache testStack

	cloud := newTestStack(t, instance.RoleCloud, func() []replica.Instance {
		return []replica.Instance{{Name: "ELW 1", ServerID: cache.id, PublicKey: cache.public}}
	})
	cache = newTestStack(t, instance.RoleCache, func() []replica.Instance { return nil })

	cloudDB, node, _ := startNode(t, "address_cloud", cloud.cfg)

	srv := httptest.NewServer(node.Handler())
	t.Cleanup(srv.Close)

	public := filepath.Join(t.TempDir(), "cloud.pem")
	if err := os.WriteFile(public, []byte(cloud.public), 0o600); err != nil {
		t.Fatal(err)
	}

	exec := func(sql string) {
		t.Helper()

		if _, err := cloudDB.Exec(t.Context(), sql); err != nil {
			t.Fatal(err)
		}
	}

	// A street of a collector, which stays at the cloud.
	exec(`INSERT INTO collectors (id, path, status, discovered_at, updated_at, settings)
		VALUES ('osm', '/osm', 'ok', now(), 'today', '{"key": "secret"}')`)
	exec(`INSERT INTO streets (name, city, district, country, latitude, longitude, collector_id)
		VALUES ('Markt', 'Bonn', '', 'DE', 50, 7, 'osm')`)

	cache.cfg.CloudURL, cache.cfg.CloudServerID, cache.cfg.CloudPublicKeyFile = srv.URL, cloud.id, public
	cacheDB, _, cacheLogouts := startNode(t, "address_cache", cache.cfg)

	count := func(query string) (n int) {
		t.Helper()

		if err := cacheDB.QueryRow(t.Context(), query).Scan(&n); err != nil {
			t.Fatal(err)
		}

		return n
	}

	eventually(t, "the street", func() bool { return count(`SELECT count(*) FROM streets WHERE collector_id = 'osm'`) == 1 })

	if n := count(`SELECT count(*) FROM collectors`); n != 0 {
		t.Errorf("the cache has %d collectors with their settings", n)
	}

	// The cache must hide what the cloud hides, without having the collector.
	lookup := func() int {
		t.Helper()

		found, err := postgres.NewSuggestStore(cacheDB).Streets(t.Context(), domain.SuggestQuery{Name: "Markt"})
		if err != nil {
			t.Fatal(err)
		}

		return len(found)
	}

	exec(`INSERT INTO hidden_collectors VALUES ('osm')`)
	eventually(t, "the street to be hidden", func() bool { return lookup() == 0 })
	exec(`DELETE FROM hidden_collectors`)
	eventually(t, "the street to be shown again", func() bool { return lookup() == 1 })

	issued := time.Now().Add(-time.Minute)
	if cacheLogouts.Revoked("s1", "", issued) {
		t.Fatal("revoked before the logout")
	}

	exec(`INSERT INTO provider_logouts (id, issuer, subject, issued_at, origin, received_at)
		VALUES ('l1', 'https://idp.example', 's1', now(), 'address', now())`)
	eventually(t, "the logout", func() bool { return cacheLogouts.Revoked("s1", "", issued) })
}

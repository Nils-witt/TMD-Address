//go:build unix

package http

import (
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
	"time"

	"nilswitt.dev/tmd-address/internal/domain"

	"github.com/coder/websocket"
	"github.com/coder/websocket/wsjson"

	"nilswitt.dev/tmd-address/internal/infrastructure/collectorexec"
	"nilswitt.dev/tmd-address/internal/infrastructure/collectorexec/collectorexectest"
	"nilswitt.dev/tmd-address/internal/infrastructure/postgres"
	"nilswitt.dev/tmd-address/internal/infrastructure/postgres/postgrestest"
	collectors "nilswitt.dev/tmd-address/internal/usecase/collectors"
	"nilswitt.dev/tmd-kit/tokens/apitoken"
)

// demoCollector describes a required street setting and a secret token,
// fails unless the token arrives, and returns one address on the street.
const demoCollector = `#!/bin/sh
case "$1" in
describe) echo '{"contractVersion":1,"name":"Demo","version":"1","settings":[
  {"key":"street","label":"Street","type":"string","required":true},
  {"key":"token","label":"Token","type":"secret"}]}';;
collect)
  [ "$COLLECTOR_SETTING_TOKEN" = "s3cret" ] || { echo "wrong token" >&2; exit 1; }
  echo '{"contractVersion":1,"addresses":[{"street":"'"$COLLECTOR_SETTING_STREET"'","district":"D","city":"C","country":"X","number":1,"postcode":"1","latitude":1,"longitude":2}]}';;
esac
`

const slowCollector = `#!/bin/sh
case "$1" in
describe) echo '{"contractVersion":1,"name":"Slow","version":"1"}';;
collect) echo "starting" >&2; sleep 30;;
esac
`

type collectorAPIFixture struct {
	apiClient

	runner   *collectors.Runner
	adminJWT string
	userJWT  string
}

func newCollectorAPIFixture(t *testing.T) collectorAPIFixture {
	t.Helper()

	db := postgrestest.OpenIsolated(t)

	dir := t.TempDir()
	for name, script := range map[string]string{"demo.sh": demoCollector, "slow": slowCollector} {
		collectorexectest.WriteExecutable(t, filepath.Join(dir, name), script)
	}

	provider, oidc := newTestOIDC(t)

	cs := postgres.NewCollectorStore(db)
	runner := collectors.NewRunner(cs, collectorexec.Processes{}, collectors.Config{
		Dir: dir, Timeout: time.Minute, RunHistory: 10, LogFlushInterval: 50 * time.Millisecond,
	})
	t.Cleanup(runner.Wait)

	handler := NewHandler(Config{
		OIDC:       oidc,
		Collectors: CollectorConfig{Runner: runner, Store: cs, AdminGroup: adminGroup},
	}, postgres.NewStreetStore(db), nil, nil, nil, apitoken.New(db, "address", nil))

	sign := func(groups ...string) string {
		claims := accessClaims(provider)
		// Without a username, runs are credited to the name.
		delete(claims, "preferred_username")
		claims["name"] = "Ada"
		claims[groupsClaim] = groups

		return provider.Token(t, claims)
	}

	return collectorAPIFixture{
		t: t, handler: handler,
		runner: runner, adminJWT: sign("users", adminGroup), userJWT: sign("users"),
	}
}

func TestCollectorAPI_ConfigureAndRun(t *testing.T) {
	t.Parallel()

	f := newCollectorAPIFixture(t)
	admin := f.adminJWT

	f.expect(http.MethodGet, "/api/collectors", f.userJWT, "", http.StatusForbidden, nil)

	var list []collectorView
	f.expect(http.MethodPost, "/api/collectors/reload", admin, "", http.StatusOK, &list)

	if len(list) != 2 || list[0].ID != "demo" || list[0].Status != domain.CollectorOK || len(list[0].SettingsSchema) != 2 {
		t.Fatalf("reload = %+v", list)
	}

	f.expect(http.MethodPost, "/api/collectors/demo/runs", admin, "", http.StatusBadRequest, nil)
	f.configureDemo()

	run := f.runDemo()

	var (
		runs []domain.CollectorRun
		view collectorView
	)

	f.expect(http.MethodGet, "/api/collectors/demo/runs?limit=5", admin, "", http.StatusOK, &runs)
	f.expect(http.MethodGet, "/api/collectors/demo", admin, "", http.StatusOK, &view)

	if len(runs) != 1 || view.LastRun == nil || view.LastRun.ID != run.ID {
		t.Errorf("runs = %+v, last run = %+v", runs, view.LastRun)
	}

	var streets []domain.Street
	f.expect(http.MethodGet, "/api/streets?name=Main", admin, "", http.StatusOK, &streets)

	if len(streets) != 1 || streets[0].CollectorID == nil || *streets[0].CollectorID != "demo" {
		t.Fatalf("streets = %+v, want Main owned by demo", streets)
	}

	// Only the collector's runs may change its rows.
	if body := f.expect(http.MethodDelete, "/api/streets/"+streets[0].ID.String(), f.userJWT, "", http.StatusConflict, nil); !strings.Contains(body, `collector \"demo\"`) {
		t.Errorf("delete owned street = %s, want it to name the collector", body)
	}

	f.expect(http.MethodDelete, "/api/collectors/demo", admin, "", http.StatusConflict, nil)
	f.expect(http.MethodGet, "/api/collectors/demo/runs?limit=0", admin, "", http.StatusBadRequest, nil)
	f.expect(http.MethodGet, "/api/collectors/nope", admin, "", http.StatusNotFound, nil)
	f.expect(http.MethodGet, "/api/collectors/nope/runs", admin, "", http.StatusNotFound, nil)
}

func TestCollectorAPI_Visibility(t *testing.T) {
	t.Parallel()

	f := newCollectorAPIFixture(t)
	f.expect(http.MethodPost, "/api/collectors/reload", f.adminJWT, "", http.StatusOK, nil)

	const path = "/api/collectors/demo/visibility"

	for _, hidden := range []bool{true, false} {
		body := `{"hidden":` + strconv.FormatBool(hidden) + `}`

		var view collectorView
		f.expect(http.MethodPut, path, f.adminJWT, body, http.StatusOK, &view)

		if view.ID != "demo" || view.Hidden != hidden {
			t.Errorf("PUT %s = %+v", body, view)
		}

		f.expect(http.MethodGet, "/api/collectors/demo", f.adminJWT, "", http.StatusOK, &view)

		if view.Hidden != hidden {
			t.Errorf("hidden = %v after PUT %s", view.Hidden, body)
		}
	}

	for _, body := range []string{`{}`, `{"hidden":null}`, `{"hidden":"yes"}`, `nope`} {
		f.expect(http.MethodPut, path, f.adminJWT, body, http.StatusBadRequest, nil)
	}

	f.expect(http.MethodPut, path, f.userJWT, `{"hidden":true}`, http.StatusForbidden, nil)
	f.expect(http.MethodPut, "/api/collectors/nope/visibility", f.adminJWT, `{"hidden":true}`, http.StatusNotFound, nil)
}

// configureDemo sets the demo collector's settings, checking that its secret
// is never returned and is kept when left out.
func (f collectorAPIFixture) configureDemo() {
	f.t.Helper()

	var view collectorView

	body := f.expect(http.MethodPut, "/api/collectors/demo/settings", f.adminJWT, `{"street":"Main","token":"s3cret"}`, http.StatusOK, &view)
	if strings.Contains(body, "s3cret") || len(view.SecretsSet) != 1 || string(view.Settings["street"]) != `"Main"` {
		f.t.Fatalf("settings response = %s, want the secret hidden", body)
	}

	f.expect(http.MethodPut, "/api/collectors/demo/settings", f.adminJWT, `{"street":"Main"}`, http.StatusOK, &view)

	if len(view.SecretsSet) != 1 {
		f.t.Fatalf("secretsSet = %v, want the token kept", view.SecretsSet)
	}

	f.expect(http.MethodPut, "/api/collectors/demo/settings", f.adminJWT, `{"nope":1}`, http.StatusBadRequest, nil)
}

// runDemo runs the demo collector to its end and returns the finished run.
func (f collectorAPIFixture) runDemo() domain.CollectorRun {
	f.t.Helper()

	var run domain.CollectorRun

	f.expect(http.MethodPost, "/api/collectors/demo/runs", f.adminJWT, "", http.StatusAccepted, &run)
	f.runner.Wait()
	f.expect(http.MethodGet, "/api/collector-runs/"+run.ID.String(), f.adminJWT, "", http.StatusOK, &run)

	if run.Status != domain.RunSucceeded || run.TriggeredBy != "Ada" || run.Stats.Streets.Created != 1 {
		f.t.Fatalf("run = %+v, want succeeded", run)
	}

	return run
}

func TestCollectorAPI_Cancel(t *testing.T) {
	t.Parallel()

	f := newCollectorAPIFixture(t)
	admin := f.adminJWT

	f.expect(http.MethodPost, "/api/collectors/reload", admin, "", http.StatusOK, nil)

	var run domain.CollectorRun
	f.expect(http.MethodPost, "/api/collectors/slow/runs", admin, "", http.StatusAccepted, &run)
	f.expect(http.MethodPost, "/api/collectors/slow/runs", admin, "", http.StatusConflict, nil)

	// The log so far shows while the run runs.
	for deadline := time.Now().Add(10 * time.Second); ; time.Sleep(20 * time.Millisecond) {
		var live domain.CollectorRun
		f.expect(http.MethodGet, "/api/collector-runs/"+run.ID.String(), admin, "", http.StatusOK, &live)

		if live.Status == domain.RunRunning && live.Log == "starting\n" {
			break
		}

		if time.Now().After(deadline) {
			t.Fatalf("running run = %+v, want status running and log %q", live, "starting\n")
		}
	}

	f.expect(http.MethodPost, "/api/collector-runs/"+run.ID.String()+"/cancel", admin, "", http.StatusAccepted, nil)
	f.runner.Wait()

	f.expect(http.MethodGet, "/api/collector-runs/"+run.ID.String(), admin, "", http.StatusOK, &run)

	if run.Status != domain.RunCancelled || run.Log != "starting\n" {
		t.Errorf("run = %+v, want cancelled with its log", run)
	}

	f.expect(http.MethodPost, "/api/collector-runs/"+run.ID.String()+"/cancel", admin, "", http.StatusConflict, nil)
	f.expect(http.MethodPost, "/api/collector-runs/00000000-0000-0000-0000-000000000000/cancel", admin, "", http.StatusNotFound, nil)
	f.expect(http.MethodGet, "/api/collector-runs/not-a-uuid", admin, "", http.StatusBadRequest, nil)
}

func TestCollectorAPI_Events(t *testing.T) {
	t.Parallel()

	f := newCollectorAPIFixture(t)
	f.configureDemoAfterReload()

	server := httptest.NewServer(f.handler)
	t.Cleanup(server.Close)

	url := "ws" + strings.TrimPrefix(server.URL, "http") + "/api/collector-events"

	if _, status, err := dialEvents(t, url, eventsProtocol, tokenProtocolPrefix+f.userJWT); err == nil || status != http.StatusForbidden {
		t.Fatalf("dial as non-admin: err %v, status %d, want 403", err, status)
	}

	if _, status, err := dialEvents(t, url, eventsProtocol); err == nil || status != http.StatusUnauthorized {
		t.Fatalf("dial without a token: err %v, status %d, want 401", err, status)
	}

	conn, _, err := dialEvents(t, url, eventsProtocol, tokenProtocolPrefix+f.adminJWT)
	if err != nil {
		t.Fatal(err)
	}

	defer func() { _ = conn.CloseNow() }()

	if conn.Subprotocol() != eventsProtocol {
		t.Fatalf("subprotocol = %q, want %q", conn.Subprotocol(), eventsProtocol)
	}

	var started domain.CollectorRun
	f.expect(http.MethodPost, "/api/collectors/demo/runs", f.adminJWT, "", http.StatusAccepted, &started)

	statuses := readRunStatuses(t, conn, started.ID.String())
	if statuses[0] != domain.RunRunning || statuses[len(statuses)-1] != domain.RunSucceeded {
		t.Errorf("statuses = %v, want running first and succeeded last", statuses)
	}
}

// dialEvents opens the events WebSocket offering protocols, and returns the
// handshake's HTTP status, if there was a response.
func dialEvents(t *testing.T, url string, protocols ...string) (*websocket.Conn, int, error) {
	t.Helper()

	conn, res, err := websocket.Dial(t.Context(), url, &websocket.DialOptions{Subprotocols: protocols})
	if res == nil {
		return conn, 0, err
	}

	if res.Body != nil { // nil after a successful handshake
		_ = res.Body.Close()
	}

	return conn, res.StatusCode, err
}

// readRunStatuses reads run events for runID until the run ends, and
// returns the statuses they carried.
func readRunStatuses(t *testing.T, conn *websocket.Conn, runID string) []domain.RunStatus {
	t.Helper()

	var statuses []domain.RunStatus

	for {
		var event collectorEvent
		if err := wsjson.Read(t.Context(), conn, &event); err != nil {
			t.Fatalf("read event after %v: %v", statuses, err)
		}

		if event.Type != "run" || event.Run.ID.String() != runID || event.Run.Log != "" {
			t.Fatalf("event = %+v, want a run event for %s without its log", event, runID)
		}

		statuses = append(statuses, event.Run.Status)
		if event.Run.Status != domain.RunRunning {
			return statuses
		}
	}
}

// configureDemoAfterReload discovers the collectors and configures demo.
func (f collectorAPIFixture) configureDemoAfterReload() {
	f.t.Helper()
	f.expect(http.MethodPost, "/api/collectors/reload", f.adminJWT, "", http.StatusOK, nil)
	f.configureDemo()
}

func TestCollectorAPI_Schedule(t *testing.T) {
	t.Parallel()

	f := newCollectorAPIFixture(t)
	f.configureDemoAfterReload()

	path := "/api/collectors/demo/schedule"

	f.expect(http.MethodPut, path, f.userJWT, `{"schedule":"@hourly"}`, http.StatusForbidden, nil)
	f.expect(http.MethodPut, path, f.adminJWT, `{}`, http.StatusBadRequest, nil)
	f.expect(http.MethodPut, path, f.adminJWT, `{"schedule":"61 * * * *"}`, http.StatusBadRequest, nil)
	f.expect(http.MethodPut, "/api/collectors/nope/schedule", f.adminJWT, `{"schedule":"@hourly"}`, http.StatusNotFound, nil)

	var view collectorView

	f.expect(http.MethodPut, path, f.adminJWT, `{"schedule":"@every 1m"}`, http.StatusOK, &view)

	if view.Schedule != "@every 1m" || view.NextRunAt == nil || time.Until(*view.NextRunAt) > time.Minute {
		t.Fatalf("view = %+v, want the schedule and its next run within a minute", view)
	}

	// Nothing is due yet; a minute later the run starts, once.
	f.runner.StartDueRuns(t.Context(), time.Now())
	f.runner.StartDueRuns(t.Context(), view.NextRunAt.Add(time.Second))
	f.runner.StartDueRuns(t.Context(), view.NextRunAt.Add(2*time.Second))
	f.runner.Wait()

	var runs []domain.CollectorRun
	f.expect(http.MethodGet, "/api/collectors/demo/runs", f.adminJWT, "", http.StatusOK, &runs)

	if len(runs) != 1 || runs[0].TriggeredBy != domain.TriggeredBySchedule || runs[0].Status != domain.RunSucceeded {
		t.Fatalf("runs = %+v, want one succeeded scheduled run", runs)
	}

	var removed collectorView
	f.expect(http.MethodPut, path, f.adminJWT, `{"schedule":""}`, http.StatusOK, &removed)

	if removed.Schedule != "" || removed.NextRunAt != nil {
		t.Errorf("view = %+v, want no schedule", removed)
	}
}

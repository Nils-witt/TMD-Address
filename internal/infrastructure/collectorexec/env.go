// Package collectorexec finds collector executables in the collectors folder
// and runs them as processes, the side of docs/collectors/contract.md that
// the app implements. It is the collectors use case's Processes; collectors
// only run on Unix-like systems.
package collectorexec

import (
	"encoding/json"
	"fmt"
	"strconv"

	"github.com/google/uuid"

	"nilswitt.dev/tmd-address/internal/domain/contract"
)

// passthroughEnv lists the variables a collector inherits from the app. All
// others stay hidden: the app's environment holds database credentials.
var passthroughEnv = []string{
	"PATH", "HOME", "TMPDIR", "LANG", "TZ",
	"HTTP_PROXY", "HTTPS_PROXY", "NO_PROXY", "SSL_CERT_FILE", "SSL_CERT_DIR",
}

// baseEnv returns the environment of every collector command: the inherited
// variables lookup finds, plus the contract version and collector ID.
func baseEnv(lookup func(string) (string, bool), collectorID string) []string {
	env := make([]string, 0, len(passthroughEnv)+2)

	for _, key := range passthroughEnv {
		if v, ok := lookup(key); ok {
			env = append(env, key+"="+v)
		}
	}

	return append(env,
		"ADDRESS_SERV_CONTRACT_VERSION="+strconv.Itoa(contract.Version),
		"ADDRESS_SERV_COLLECTOR_ID="+collectorID,
	)
}

// collectEnv returns the environment of `collect`: base plus the run ID and
// one variable per setting that has a value or default.
func collectEnv(
	base []string, runID uuid.UUID, schema []contract.SettingSpec, settings map[string]json.RawMessage,
) ([]string, error) {
	env := append(append([]string{}, base...), "ADDRESS_SERV_RUN_ID="+runID.String())

	for _, spec := range schema {
		value := settings[spec.Key]
		if value == nil {
			value = spec.Default
		}

		if value == nil {
			continue
		}

		rendered, err := spec.EnvValue(value)
		if err != nil {
			return nil, fmt.Errorf("setting %s: %w", spec.Key, err)
		}

		env = append(env, spec.EnvName()+"="+rendered)
	}

	return env, nil
}

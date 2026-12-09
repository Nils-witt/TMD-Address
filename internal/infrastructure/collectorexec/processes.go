package collectorexec

import (
	"context"
	"io"
	"os"
	"time"

	"github.com/google/uuid"

	"nilswitt.dev/tmd-address/internal/domain"
	"nilswitt.dev/tmd-address/internal/usecase/collectors"
)

// Processes runs the collectors as processes on this machine. It is the
// collectors use case's Processes port.
type Processes struct{}

// Discover implements the port with the package's Discover.
func (Processes) Discover(ctx context.Context, dir string, describeTimeout time.Duration) ([]domain.Discovered, error) {
	return Discover(ctx, dir, describeTimeout)
}

// Collect runs `collect` of c for the run runID, with c's settings in its
// environment and its stderr written to log, and returns its stdout and exit
// code. A non-zero exit is not an error; settings that can't be passed on,
// failing to start and ctx ending are. The exit code is -1 when the process
// was killed or the settings kept it from starting.
func (Processes) Collect(
	ctx context.Context, c domain.Collector, runID uuid.UUID, log io.Writer,
) (stdout []byte, exitCode int, err error) {
	env, err := collectEnv(baseEnv(os.LookupEnv, c.ID), runID, c.SettingsSchema, c.Settings)
	if err != nil {
		return nil, -1, err
	}

	result, err := runCommand(ctx, c.Path, []string{"collect"}, env, log)

	return result.stdout, result.exitCode, err
}

var _ collectors.Processes = Processes{}

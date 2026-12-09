//go:build !unix

package collectorexec

import (
	"context"
	"errors"
	"io"
)

// Supported reports whether collectors can run on this OS.
const Supported = false

var errUnsupported = errors.New("collectors are only supported on Unix-like systems")

type commandResult struct {
	stdout   []byte
	exitCode int
}

func runCommand(context.Context, string, []string, []string, io.Writer) (commandResult, error) {
	return commandResult{}, errUnsupported
}

func isExecutable(string) bool { return false }

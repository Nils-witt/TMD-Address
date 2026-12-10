//go:build unix

// Package collectorexectest writes collector executables for tests that run
// them.
package collectorexectest

import (
	"os"
	"syscall"
	"testing"
)

// WriteExecutable writes an executable file at path.
//
// Starting a file fails with ETXTBSY ("text file busy") while any process
// holds it open for writing. A parallel test that forks while the file is
// open hands that descriptor to its child until the child execs, so the file
// is written under syscall.ForkLock, which every fork takes for writing
// (golang/go#22315).
func WriteExecutable(t *testing.T, path, content string) {
	t.Helper()

	syscall.ForkLock.RLock()
	//nolint:gosec // a collector has to be executable
	err := os.WriteFile(path, []byte(content), 0o700)

	syscall.ForkLock.RUnlock()

	if err != nil {
		t.Fatal(err)
	}
}

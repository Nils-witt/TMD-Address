package collectorexec

import (
	"strings"
	"unicode/utf8"
)

// tailWriter keeps the last max bytes written to it. Only the command's
// stderr copier writes to it, and it is read once the command is done, so it
// needs no lock.
type tailWriter struct {
	max int
	buf []byte
}

// Write implements io.Writer. It never fails.
func (t *tailWriter) Write(p []byte) (int, error) {
	t.buf = append(t.buf, p...)

	if over := len(t.buf) - t.max; over > 0 {
		// Copying keeps the buffer from growing without bound.
		t.buf = append(t.buf[:0:0], t.buf[over:]...)
	}

	return len(p), nil
}

// String returns the kept bytes as valid UTF-8 without NUL bytes.
func (t *tailWriter) String() string {
	return strings.ReplaceAll(strings.ToValidUTF8(string(t.buf), string(utf8.RuneError)), "\x00", "")
}

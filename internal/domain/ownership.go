package domain

import (
	"errors"
	"fmt"
	"strings"
)

// ErrOwnedByCollector is matched by the errors of writes refused because
// they would change rows a collector owns: only its runs may do that.
var ErrOwnedByCollector = errors.New("owned by a collector")

// OwnedByCollectorError is a write refused because it would change rows of
// the named collectors.
type OwnedByCollectorError struct {
	CollectorIDs []string
	reason       string
}

func (e *OwnedByCollectorError) Error() string { return e.reason }

// Is makes the error match ErrOwnedByCollector.
func (e *OwnedByCollectorError) Is(target error) bool { return target == ErrOwnedByCollector }

// NewOwnedByCollectorError returns an OwnedByCollectorError whose message is format with the
// collectors named in place of its one %s.
func NewOwnedByCollectorError(collectorIDs []string, format string) error {
	quoted := make([]string, len(collectorIDs))
	for i, id := range collectorIDs {
		quoted[i] = fmt.Sprintf("%q", id)
	}

	names := "collector " + quoted[0]
	if len(quoted) > 1 {
		names = "collectors " + strings.Join(quoted, ", ")
	}

	return &OwnedByCollectorError{CollectorIDs: collectorIDs, reason: fmt.Sprintf(format, names)}
}

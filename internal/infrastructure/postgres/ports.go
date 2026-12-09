package postgres

import "nilswitt.dev/tmd-address/internal/usecase/collectors"

// The use cases' ports this package implements.
var _ collectors.Store = (*CollectorStore)(nil)

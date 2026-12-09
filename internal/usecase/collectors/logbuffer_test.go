package collectors

import (
	"sync"
	"testing"
)

func TestTailBuffer(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name   string
		writes []string
		want   string
	}{
		{name: "fits", writes: []string{"ab", "cd"}, want: "abcd"},
		{name: "keeps the end", writes: []string{"abcdef", "gh"}, want: "[earlier output truncated]\ndefgh"},
		{name: "drops NUL bytes", writes: []string{"a\x00b"}, want: "ab"},
		{name: "replaces invalid UTF-8", writes: []string{"a\xffb"}, want: "a�b"},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			b := &tailBuffer{max: 5}
			for _, w := range tt.writes {
				if n, err := b.Write([]byte(w)); n != len(w) || err != nil {
					t.Fatalf("Write = %d, %v", n, err)
				}
			}

			if got := b.String(); got != tt.want {
				t.Errorf("String = %q, want %q", got, tt.want)
			}
		})
	}
}

func TestTailBuffer_Snapshot(t *testing.T) {
	t.Parallel()

	b := &tailBuffer{max: 1 << 10}

	if s, n := b.Snapshot(); s != "" || n != 0 {
		t.Fatalf("empty Snapshot = %q, %d", s, n)
	}

	var wg sync.WaitGroup

	// Writes race reads, as stderr does with saving the log; -race checks
	// the locking.
	for range 4 {
		wg.Go(func() {
			for range 50 {
				_, _ = b.Write([]byte("x"))
				_, _ = b.Snapshot()
			}
		})
	}

	wg.Wait()

	s, n := b.Snapshot()
	if len(s) != 200 || n != 200 {
		t.Errorf("Snapshot = %d bytes, %d writes, want 200 and 200", len(s), n)
	}

	if _, again := b.Snapshot(); again != n {
		t.Errorf("Snapshot without writes = %d writes, want %d", again, n)
	}
}

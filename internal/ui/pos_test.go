package ui

import (
	"errors"
	"testing"
)

func TestNewSubmissionIDUsesRandomBytes(t *testing.T) {
	original := randomRead
	t.Cleanup(func() { randomRead = original })

	seen := map[string]bool{}
	for i := 0; i < 100; i++ {
		id := newSubmissionID()
		if len(id) != 32 {
			t.Fatalf("random submission id %q has length %d, want 32", id, len(id))
		}
		if seen[id] {
			t.Fatalf("duplicate submission id %q", id)
		}
		seen[id] = true
	}
}

func TestNewSubmissionIDFallsBackWhenEntropyFails(t *testing.T) {
	original := randomRead
	t.Cleanup(func() { randomRead = original })
	randomRead = func([]byte) (int, error) { return 0, errors.New("entropy unavailable") }

	first := newSubmissionID()
	second := newSubmissionID()
	if first == "" || second == "" {
		t.Fatal("fallback submission id must not be empty")
	}
	if first == second {
		t.Fatalf("fallback submission ids collided: %q", first)
	}
	for _, id := range []string{first, second} {
		if len(id) > 64 {
			t.Fatalf("submission id %q is longer than the database limit", id)
		}
	}
}

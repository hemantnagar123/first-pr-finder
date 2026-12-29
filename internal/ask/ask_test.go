package ask

import (
	"testing"
	"time"
)

func TestQuestionHash(t *testing.T) {
	if questionHash("How do I  run the tests?") != questionHash(" how do i run the tests ") {
		t.Error("capital letters, spaces and the end mark must not matter")
	}
	if questionHash("run tests") == questionHash("run test") {
		t.Error("different questions must have different hashes")
	}
}

func TestFingerprint(t *testing.T) {
	s, day := &Service{Secret: "a"}, today()
	first := s.fingerprint(day, "192.0.2.1")
	if first != s.fingerprint(day, "192.0.2.1") {
		t.Error("must stay the same for a day")
	}
	if first == s.fingerprint(day.Add(24*time.Hour), "192.0.2.1") || first == (&Service{Secret: "b"}).fingerprint(day, "192.0.2.1") {
		t.Error("must change with the day and the secret")
	}
}

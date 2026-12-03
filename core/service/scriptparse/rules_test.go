package scriptparse

import "testing"

func TestSanitizeCastRole(t *testing.T) {
	if sanitizeCastRole("protagonist") != "protagonist" {
		t.Fatal(sanitizeCastRole("protagonist"))
	}
	if sanitizeCastRole("主角") != "protagonist" {
		t.Fatal(sanitizeCastRole("主角"))
	}
	if sanitizeCastRole("antagonist") != "supporting" {
		t.Fatal(sanitizeCastRole("antagonist"))
	}
	if sanitizeCastRole("") != "supporting" {
		t.Fatal("empty should default supporting")
	}
	// Must not confuse with segment roles.
	if sanitizeCastRole("face_anchor") != "supporting" {
		t.Fatal("segment role must not pass through as cast role")
	}
}

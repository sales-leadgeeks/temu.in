package secretbox

import (
	"bytes"
	"errors"
	"testing"
)

func TestBox(t *testing.T) {
	old, err := New("old key")
	if err != nil {
		t.Fatal(err)
	}
	sealed := old.Seal([]byte("secret"), "user:1")
	if bytes.Contains(sealed, []byte("secret")) || bytes.Equal(sealed, old.Seal([]byte("secret"), "user:1")) {
		t.Error("not encrypted with a fresh nonce")
	}
	rotated, err := New("new key", "old key", "")
	if err != nil {
		t.Fatal(err)
	}
	for name, b := range map[string]*Box{"same key": old, "after a rotation": rotated} {
		if got, err := b.Open(sealed, "user:1"); err != nil || string(got) != "secret" {
			t.Errorf("%s: %q %v", name, got, err)
		}
	}
	if _, err := old.Open(rotated.Seal([]byte("x"), "user:1"), "user:1"); !errors.Is(err, ErrUnreadable) {
		t.Errorf("a rotated box still encrypts with the old key: %v", err)
	}
	if _, err := old.Open(sealed, "user:2"); !errors.Is(err, ErrUnreadable) {
		t.Errorf("another user's value: %v", err)
	}
	sealed[len(sealed)-1] ^= 1
	if _, err := old.Open(sealed, "user:1"); !errors.Is(err, ErrUnreadable) {
		t.Errorf("changed value: %v", err)
	}
	if _, err := New(""); err == nil {
		t.Error("an empty key is accepted")
	}
}

// Package secretbox encrypts the few values that must be readable again, such as
// the secrets of authenticator apps. A copy of the database alone does not
// reveal them.
package secretbox

import (
	"crypto/aes"
	"crypto/cipher"
	"crypto/rand"
	"crypto/sha256"
	"errors"
	"fmt"
)

var ErrUnreadable = errors.New("the value was not encrypted with a known key")

// Box encrypts with the first key and also reads what earlier keys encrypted.
type Box struct{ keys []cipher.AEAD }

// New takes the current key and, while keys are being changed, the previous one.
// Any long random text is a key.
func New(current string, previous ...string) (*Box, error) {
	b := &Box{}
	for i, key := range append([]string{current}, previous...) {
		if key == "" {
			if i == 0 {
				return nil, errors.New("an encryption key is required")
			}
			continue
		}
		sum := sha256.Sum256([]byte(key))
		block, err := aes.NewCipher(sum[:])
		if err != nil {
			return nil, err
		}
		aead, err := cipher.NewGCMWithRandomNonce(block)
		if err != nil {
			return nil, err
		}
		b.keys = append(b.keys, aead)
	}
	return b, nil
}

// Seal encrypts a value. purpose says what and whose it is; the value cannot be
// read under another purpose, so rows cannot be swapped.
func (b *Box) Seal(value []byte, purpose string) []byte {
	return b.keys[0].Seal(nil, nil, value, []byte(purpose))
}

func (b *Box) Open(sealed []byte, purpose string) ([]byte, error) {
	for _, key := range b.keys {
		if value, err := key.Open(nil, nil, sealed, []byte(purpose)); err == nil {
			return value, nil
		}
	}
	return nil, fmt.Errorf("%s: %w", purpose, ErrUnreadable)
}

// Reseal encrypts a value with the current key if an earlier one was used.
func (b *Box) Reseal(sealed []byte, purpose string) (out []byte, changed bool, err error) {
	if _, err := b.keys[0].Open(nil, nil, sealed, []byte(purpose)); err == nil {
		return sealed, false, nil
	}
	value, err := b.Open(sealed, purpose)
	if err != nil {
		return nil, false, err
	}
	return b.Seal(value, purpose), true, nil
}

// Random returns n random bytes.
func Random(n int) []byte {
	b := make([]byte, n)
	_, _ = rand.Read(b) // never fails; see crypto/rand
	return b
}

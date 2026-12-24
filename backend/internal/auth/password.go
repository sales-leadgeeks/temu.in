package auth

import (
	_ "embed"
	"net/http"
	"strings"
	"sync"
	"unicode"
	"unicode/utf8"

	"golang.org/x/crypto/bcrypt"

	"temu.in/backend/internal/apierr"
)

// common_passwords.txt is derived from the MIT-licensed zxcvbn frequency list,
// plus a few Indonesian favourites. One lowercase entry per line.
//
//go:embed common_passwords.txt
var commonPasswordList string

var commonPasswords = sync.OnceValue(func() map[string]struct{} {
	set := make(map[string]struct{}, 20000)
	for line := range strings.Lines(commonPasswordList) {
		set[strings.TrimSpace(line)] = struct{}{}
	}
	return set
})

const (
	minPasswordRunes = 10
	// bcrypt ignores everything after 72 bytes, so longer input is refused
	// instead of being cut silently.
	maxPasswordBytes = 72
)

var (
	ErrPasswordShort  = apierr.New(http.StatusBadRequest, "password_too_short", "use at least 10 characters")
	ErrPasswordLong   = apierr.New(http.StatusBadRequest, "password_too_long", "use at most 72 characters")
	ErrPasswordCommon = apierr.New(http.StatusBadRequest, "password_too_common", "this password is too easy to guess")
)

// CheckPassword applies the password policy. email may be empty.
func CheckPassword(password, email string) error {
	if utf8.RuneCountInString(password) < minPasswordRunes {
		return ErrPasswordShort
	}
	if len(password) > maxPasswordBytes {
		return ErrPasswordLong
	}
	lower := strings.ToLower(password)
	// "password2026!" is still "password": digits and symbols around a common
	// password do not make it a good one.
	core := strings.TrimFunc(lower, func(r rune) bool { return !unicode.IsLetter(r) })
	local, _, _ := strings.Cut(strings.ToLower(email), "@")
	if _, common := commonPasswords()[lower]; common || distinctRunes(lower) < 5 || isSequence(lower) || (len(local) >= 4 && core == local) {
		return ErrPasswordCommon
	}
	if _, common := commonPasswords()[core]; common && core != "" {
		return ErrPasswordCommon
	}
	return nil
}

func distinctRunes(s string) int {
	seen := map[rune]struct{}{}
	for _, r := range s {
		seen[r] = struct{}{}
	}
	return len(seen)
}

// isSequence catches runs such as 1234567890 and abcdefghij.
func isSequence(s string) bool {
	runes := []rune(s)
	steps := 0
	for i := 1; i < len(runes); i++ {
		if d := runes[i] - runes[i-1]; d == 1 || d == -1 {
			steps++
		}
	}
	return steps >= len(runes)-2
}

// HashCost is the bcrypt work factor. Tests lower it.
var HashCost = 12

// HashPassword hashes a password that passed CheckPassword.
func HashPassword(password string) (string, error) {
	hash, err := bcrypt.GenerateFromPassword([]byte(password), HashCost)
	return string(hash), err
}

// dummyHash makes a login for an unknown account take as long as a real one.
var dummyHash = sync.OnceValue(func() []byte {
	hash, _ := bcrypt.GenerateFromPassword([]byte("no such account"), HashCost)
	return hash
})

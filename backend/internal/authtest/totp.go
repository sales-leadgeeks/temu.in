package authtest

import (
	"crypto/hmac"
	"crypto/sha1" //nolint:gosec // what RFC 6238 asks for
	"encoding/base32"
	"encoding/binary"
	"fmt"
	"testing"
	"time"
)

// Code shows what an authenticator app would show at a moment. It does not share
// code with package auth, so a mistake there cannot hide.
func Code(t testing.TB, secret string, at time.Time) string {
	t.Helper()
	key, err := base32.StdEncoding.WithPadding(base32.NoPadding).DecodeString(secret)
	if err != nil {
		t.Fatal(err)
	}
	mac := hmac.New(sha1.New, key)
	_ = binary.Write(mac, binary.BigEndian, at.Unix()/30)
	sum := mac.Sum(nil)
	n := binary.BigEndian.Uint32(sum[sum[19]&15:]) & 0x7fffffff
	return fmt.Sprintf("%06d", n%1_000_000)
}

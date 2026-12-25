package auth

import (
	"net/url"
	"testing"
	"time"
)

// Test values of RFC 6238, appendix B, shortened to six digits.
func TestTOTPVectors(t *testing.T) {
	secret := []byte("12345678901234567890")
	for at, want := range map[int64]string{59: "287082", 1111111109: "081804", 1111111111: "050471", 1234567890: "005924", 2000000000: "279037", 20000000000: "353130"} {
		if got := totpCode(secret, at/totpPeriod); got != want {
			t.Errorf("at %d: %s, want %s", at, got, want)
		}
	}
}

func TestTOTPWindow(t *testing.T) {
	secret := []byte("12345678901234567890")
	now := time.Unix(1111111111, 0)
	current := now.Unix() / totpPeriod
	for offset, want := range map[int64]bool{-2: false, -1: true, 0: true, 1: true, 2: false} {
		if step, ok := matchTOTP(secret, totpCode(secret, current+offset), now, 0); ok != want || (ok && step != current+offset) {
			t.Errorf("a code %d steps away: %v", offset, ok)
		}
	}
	if _, ok := matchTOTP(secret, totpCode(secret, current), now, current); ok {
		t.Error("a code works twice")
	}
	if _, ok := matchTOTP(secret, "", now, 0); ok {
		t.Error("an empty code works")
	}
}

func TestTOTPURI(t *testing.T) {
	u, err := url.Parse(totpURI([]byte("12345678901234567890"), "budi+toko@example.test"))
	if err != nil || u.Scheme != "otpauth" || u.Host != "totp" || u.Path != "/Temu.in:budi+toko@example.test" || u.Query().Get("secret") != "GEZDGNBVGY3TQOJQGEZDGNBVGY3TQOJQ" || u.Query().Get("issuer") != "Temu.in" {
		t.Errorf("uri = %v %v", u, err)
	}
}

package auth

import (
	"crypto/hmac"
	"crypto/sha1" //nolint:gosec // RFC 6238; the only algorithm every authenticator app knows
	"crypto/subtle"
	"encoding/base32"
	"encoding/binary"
	"fmt"
	"net/url"
	"time"
)

// Time-based one-time passwords (RFC 6238) as authenticator apps show them: six
// digits, a new code every 30 seconds.
const (
	totpPeriod = 30
	totpDigits = 1_000_000
	// totpSkew is how many steps a phone's clock may be off.
	totpSkew = 1
)

var base32NoPad = base32.StdEncoding.WithPadding(base32.NoPadding)

func totpCode(secret []byte, step int64) string {
	mac := hmac.New(sha1.New, secret)
	var counter [8]byte
	binary.BigEndian.PutUint64(counter[:], uint64(step))
	mac.Write(counter[:])
	sum := mac.Sum(nil)
	offset := sum[len(sum)-1] & 0x0f
	return fmt.Sprintf("%06d", (binary.BigEndian.Uint32(sum[offset:])&0x7fffffff)%totpDigits)
}

// matchTOTP returns the step a code belongs to. Steps up to lastStep were used
// already.
func matchTOTP(secret []byte, code string, now time.Time, lastStep int64) (int64, bool) {
	current := now.Unix() / totpPeriod
	for step := current - totpSkew; step <= current+totpSkew; step++ {
		if step > lastStep && subtle.ConstantTimeCompare([]byte(totpCode(secret, step)), []byte(code)) == 1 {
			return step, true
		}
	}
	return 0, false
}

// totpURI is what authenticator apps read from a QR code.
func totpURI(secret []byte, email string) string {
	q := url.Values{"secret": {base32NoPad.EncodeToString(secret)}, "issuer": {"Temu.in"}}
	return (&url.URL{Scheme: "otpauth", Host: "totp", Path: "/Temu.in:" + email, RawQuery: q.Encode()}).String()
}

package security

import (
	"crypto/hmac"
	"crypto/rand"
	"crypto/sha1"
	"crypto/subtle"
	"encoding/base32"
	"encoding/base64"
	"encoding/binary"
	"fmt"
	"net/url"
	"strings"
	"time"

	"rsc.io/qr"
)

const (
	TOTPPeriod = 30
	totpDigits = 6
	totpSkew   = 1
)

var base32NoPadding = base32.StdEncoding.WithPadding(base32.NoPadding)

func GenerateTOTPSecret() (string, error) {
	raw := make([]byte, 20)
	if _, err := rand.Read(raw); err != nil {
		return "", err
	}

	return base32NoPadding.EncodeToString(raw), nil
}

func TOTPStep(at time.Time) int64 {
	return at.Unix() / TOTPPeriod
}

func TOTPCode(secret string, step int64) (string, error) {
	key, err := decodeSecret(secret)
	if err != nil {
		return "", err
	}

	return hotp(key, uint64(step), totpDigits), nil
}

func TOTPAt(secret string, at time.Time) (string, error) {
	return TOTPCode(secret, TOTPStep(at))
}

func VerifyTOTP(secret, code string, at time.Time, lastStep int64) (int64, bool) {
	code = strings.ReplaceAll(strings.TrimSpace(code), " ", "")
	if len(code) != totpDigits {
		return 0, false
	}

	current := TOTPStep(at)
	matched := int64(-1)

	for step := current - totpSkew; step <= current+totpSkew; step++ {
		if step <= lastStep {
			continue
		}

		expected, err := TOTPCode(secret, step)
		if err != nil {
			return 0, false
		}

		if subtle.ConstantTimeCompare([]byte(expected), []byte(code)) == 1 {
			matched = step
		}
	}

	return matched, matched >= 0
}

func OTPAuthURL(issuer, account, secret string) string {
	query := url.Values{}
	query.Set("secret", secret)
	query.Set("issuer", issuer)
	query.Set("algorithm", "SHA1")
	query.Set("digits", fmt.Sprint(totpDigits))
	query.Set("period", fmt.Sprint(TOTPPeriod))

	label := url.PathEscape(issuer + ":" + account)

	return "otpauth://totp/" + label + "?" + query.Encode()
}

func QRDataURL(content string) (string, error) {
	code, err := qr.Encode(content, qr.M)
	if err != nil {
		return "", err
	}

	return "data:image/png;base64," + base64.StdEncoding.EncodeToString(code.PNG()), nil
}

func decodeSecret(secret string) ([]byte, error) {
	cleaned := strings.ToUpper(strings.ReplaceAll(strings.TrimSpace(secret), " ", ""))

	return base32NoPadding.DecodeString(strings.TrimRight(cleaned, "="))
}

func hotp(key []byte, counter uint64, digits int) string {
	mac := hmac.New(sha1.New, key)

	var message [8]byte
	binary.BigEndian.PutUint64(message[:], counter)
	mac.Write(message[:])

	sum := mac.Sum(nil)
	offset := sum[len(sum)-1] & 0x0f
	value := binary.BigEndian.Uint32(sum[offset:offset+4]) & 0x7fffffff

	modulus := uint32(1)
	for range digits {
		modulus *= 10
	}

	return fmt.Sprintf("%0*d", digits, value%modulus)
}

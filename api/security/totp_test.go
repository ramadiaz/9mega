package security_test

import (
	"bytes"
	"encoding/base32"
	"encoding/base64"
	"image/png"
	"strings"
	"testing"
	"time"

	"app/security"
)

var rfcSecret = base32.StdEncoding.EncodeToString([]byte(strings.Repeat("1234567890", 2)))

func TestTOTPMatchesRFC6238Vectors(t *testing.T) {
	vectors := []struct {
		unix int64
		code string
	}{
		{59, "287082"},
		{1111111109, "081804"},
		{1111111111, "050471"},
		{1234567890, "005924"},
		{2000000000, "279037"},
		{20000000000, "353130"},
	}

	for _, vector := range vectors {
		got, err := security.TOTPAt(rfcSecret, time.Unix(vector.unix, 0))
		if err != nil {
			t.Fatal(err)
		}

		if got != vector.code {
			t.Errorf("TOTPAt(%d) = %s, want %s", vector.unix, got, vector.code)
		}
	}
}

func TestVerifyTOTPAcceptsOneStepOfSkew(t *testing.T) {
	now := time.Unix(1111111111, 0)
	step := security.TOTPStep(now)

	for offset, wantOK := range map[int64]bool{-2: false, -1: true, 0: true, 1: true, 2: false} {
		code, _ := security.TOTPCode(rfcSecret, step+offset)

		got, ok := security.VerifyTOTP(rfcSecret, code, now, 0)
		if ok != wantOK {
			t.Errorf("offset %d: ok = %v, want %v", offset, ok, wantOK)
		}

		if ok && got != step+offset {
			t.Errorf("offset %d: step = %d, want %d", offset, got, step+offset)
		}
	}
}

func TestVerifyTOTPRejectsUsedSteps(t *testing.T) {
	now := time.Unix(1111111111, 0)
	step := security.TOTPStep(now)
	code, _ := security.TOTPCode(rfcSecret, step)

	if _, ok := security.VerifyTOTP(rfcSecret, code, now, step-1); !ok {
		t.Fatal("a fresh step must be accepted")
	}

	if _, ok := security.VerifyTOTP(rfcSecret, code, now, step); ok {
		t.Fatal("the step that was already used must be rejected")
	}

	if _, ok := security.VerifyTOTP(rfcSecret, code, now, step+5); ok {
		t.Fatal("an older step than the last used one must be rejected")
	}
}

func TestVerifyTOTPRejectsMalformedCodes(t *testing.T) {
	now := time.Unix(1111111111, 0)

	for _, code := range []string{"", "12345", "1234567", "abcdef", "050 47"} {
		if _, ok := security.VerifyTOTP(rfcSecret, code, now, 0); ok {
			t.Errorf("code %q must be rejected", code)
		}
	}

	if _, ok := security.VerifyTOTP("bukan base32 !!", "050471", now, 0); ok {
		t.Error("an invalid secret must never verify")
	}
}

func TestVerifyTOTPIgnoresSpaces(t *testing.T) {
	now := time.Unix(1111111111, 0)

	if _, ok := security.VerifyTOTP(rfcSecret, " 050 471 ", now, 0); !ok {
		t.Fatal("spaces around the code must be ignored")
	}
}

func TestGenerateTOTPSecretIsBase32(t *testing.T) {
	secret, err := security.GenerateTOTPSecret()
	if err != nil {
		t.Fatal(err)
	}

	if len(secret) != 32 {
		t.Fatalf("secret length = %d, want 32", len(secret))
	}

	if _, err := security.TOTPAt(secret, time.Now()); err != nil {
		t.Fatal(err)
	}
}

func TestQRDataURLIsAPNG(t *testing.T) {
	content := security.OTPAuthURL("Artemis", "admin", rfcSecret)

	if !strings.HasPrefix(content, "otpauth://totp/Artemis:admin?") || !strings.Contains(content, "secret="+rfcSecret) {
		t.Fatalf("unexpected otpauth url %q", content)
	}

	dataURL, err := security.QRDataURL(content)
	if err != nil {
		t.Fatal(err)
	}

	encoded, ok := strings.CutPrefix(dataURL, "data:image/png;base64,")
	if !ok {
		t.Fatalf("data url prefix wrong: %.30s", dataURL)
	}

	raw, err := base64.StdEncoding.DecodeString(encoded)
	if err != nil {
		t.Fatal(err)
	}

	img, err := png.Decode(bytes.NewReader(raw))
	if err != nil {
		t.Fatal(err)
	}

	if img.Bounds().Dx() < 21 || img.Bounds().Dx() != img.Bounds().Dy() {
		t.Fatalf("unexpected QR size %v", img.Bounds())
	}
}

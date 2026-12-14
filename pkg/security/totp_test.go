package security

import (
	"testing"
	"time"
)

func TestTOTPGenerateAndVerify(t *testing.T) {
	secret, err := GenerateTOTPSecret()
	if err != nil {
		t.Fatalf("generate secret: %v", err)
	}
	now := time.Unix(1796559120, 0).UTC()
	code, err := GenerateTOTPCode(secret, now)
	if err != nil {
		t.Fatalf("generate code: %v", err)
	}
	if !VerifyTOTP(secret, code, now) {
		t.Fatalf("expected current code %s to verify", code)
	}
	if !VerifyTOTP(secret, code, now.Add(30*time.Second)) {
		t.Fatalf("expected +30s skew to verify")
	}
	if VerifyTOTP(secret, code, now.Add(90*time.Second)) {
		t.Fatalf("expected +90s skew to fail")
	}
}

func TestTOTPReplayGuard(t *testing.T) {
	secret, err := GenerateTOTPSecret()
	if err != nil {
		t.Fatalf("generate secret: %v", err)
	}
	now := time.Unix(1796559120, 0).UTC()
	code, err := GenerateTOTPCode(secret, now)
	if err != nil {
		t.Fatalf("generate code: %v", err)
	}
	g := NewTOTPReplayGuard()
	if !g.VerifyOnce("admin_1", secret, code, now) {
		t.Fatalf("first use should succeed")
	}
	if g.VerifyOnce("admin_1", secret, code, now.Add(5*time.Second)) {
		t.Fatalf("replayed TOTP code within same window must be rejected")
	}
}

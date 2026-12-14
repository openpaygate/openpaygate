package security

import (
	"bytes"
	"fmt"
	"strings"
	"testing"
	"time"
)

func TestKeyring_VersionedRotationAndLegacyFallback(t *testing.T) {
	k1 := bytes.Repeat([]byte{0x11}, 32)
	k2 := bytes.Repeat([]byte{0x22}, 32)

	// Legacy unprefixed ciphertext encrypted with k1.
	legacyCT, err := EncryptAESGCM(k1, []byte("legacy-secret"))
	if err != nil {
		t.Fatalf("EncryptAESGCM: %v", err)
	}

	kr, err := NewKeyring("k2", map[string][]byte{"k1": k1, "k2": k2}, "k1")
	if err != nil {
		t.Fatalf("NewKeyring: %v", err)
	}

	// Decrypt legacy unprefixed ciphertext.
	plain, err := kr.Decrypt(legacyCT)
	if err != nil || string(plain) != "legacy-secret" {
		t.Fatalf("expected legacy-secret, got %q err=%v", plain, err)
	}

	// New encryptions use k2: prefix and round-trip cleanly.
	v2CT, err := kr.Encrypt([]byte("rotated-secret"))
	if err != nil {
		t.Fatalf("kr.Encrypt: %v", err)
	}
	if !strings.HasPrefix(v2CT, "k2:") {
		t.Fatalf("expected k2: prefix, got %q", v2CT)
	}
	plain2, err := kr.Decrypt(v2CT)
	if err != nil || string(plain2) != "rotated-secret" {
		t.Fatalf("expected rotated-secret, got %q err=%v", plain2, err)
	}
}

func TestTOTPReplayGuard_BoundedAndTTLEviction(t *testing.T) {
	secret, err := GenerateTOTPSecret()
	if err != nil {
		t.Fatalf("GenerateTOTPSecret: %v", err)
	}
	guard := NewTOTPReplayGuardWithLimit(3)
	t0 := time.Unix(1_700_000_000, 0).UTC()

	for i := 0; i < 6; i++ {
		ts := t0.Add(time.Duration(i*30) * time.Second)
		code, err := GenerateTOTPCode(secret, ts)
		if err != nil {
			t.Fatalf("GenerateTOTPCode: %v", err)
		}
		if !guard.VerifyOnce(fmt.Sprintf("user-%d", i), secret, code, ts) {
			t.Fatalf("expected user-%d first verify to succeed", i)
		}
		if guard.Len() > 3 {
			t.Fatalf("expected guard bounded at 3 entries, got %d", guard.Len())
		}
	}

	// Replay of the most recent user must be rejected.
	tLast := t0.Add(5 * 30 * time.Second)
	codeLast, _ := GenerateTOTPCode(secret, tLast)
	if guard.VerifyOnce("user-5", secret, codeLast, tLast) {
		t.Fatalf("expected replay for user-5 to be rejected")
	}

	// After >5 minutes (>10 steps), expired entries are evicted.
	tLater := tLast.Add(6 * time.Minute)
	codeLater, _ := GenerateTOTPCode(secret, tLater)
	if !guard.VerifyOnce("user-fresh", secret, codeLater, tLater) {
		t.Fatalf("expected fresh user after TTL to succeed")
	}
}

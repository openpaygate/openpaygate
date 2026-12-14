package security

import (
	"crypto/aes"
	"crypto/cipher"
	"crypto/hmac"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"fmt"
	"io"
	"strings"
)

// EncryptAESGCM encrypts plaintext using a 32-byte key and returns base64(nonce || ciphertext).
func EncryptAESGCM(key, plaintext []byte) (string, error) {
	block, err := aes.NewCipher(key)
	if err != nil {
		return "", err
	}
	gcm, err := cipher.NewGCM(block)
	if err != nil {
		return "", err
	}
	nonce := make([]byte, gcm.NonceSize())
	if _, err := io.ReadFull(rand.Reader, nonce); err != nil {
		return "", err
	}
	sealed := gcm.Seal(nonce, nonce, plaintext, nil)
	return base64.StdEncoding.EncodeToString(sealed), nil
}

// DecryptAESGCM decrypts a base64(nonce || ciphertext) string produced by EncryptAESGCM.
func DecryptAESGCM(key []byte, encoded string) ([]byte, error) {
	raw, err := base64.StdEncoding.DecodeString(encoded)
	if err != nil {
		return nil, err
	}
	block, err := aes.NewCipher(key)
	if err != nil {
		return nil, err
	}
	gcm, err := cipher.NewGCM(block)
	if err != nil {
		return nil, err
	}
	if len(raw) < gcm.NonceSize() {
		return nil, fmt.Errorf("ciphertext too short")
	}
	nonce, ct := raw[:gcm.NonceSize()], raw[gcm.NonceSize():]
	return gcm.Open(nil, nonce, ct, nil)
}

// Keyring supports backward-compatible versioned AES-GCM encryption (e.g. "k2:<base64>")
// for zero-downtime APP_MASTER_KEY rotation while still decrypting legacy unprefixed ciphertexts.
type Keyring struct {
	primaryID string
	legacyID  string
	keys      map[string][]byte
}

// NewKeyring constructs a versioned AES-GCM keyring.
// primaryID is used for new Encrypt calls; optional legacyID (defaults to primaryID) is used
// first when decrypting legacy unprefixed base64 ciphertexts.
func NewKeyring(primaryID string, keys map[string][]byte, legacyID ...string) (*Keyring, error) {
	primaryID = strings.TrimSpace(primaryID)
	if primaryID == "" || strings.Contains(primaryID, ":") {
		return nil, fmt.Errorf("invalid primary key id %q", primaryID)
	}
	if len(keys) == 0 {
		return nil, fmt.Errorf("keyring must contain at least one key")
	}
	copied := make(map[string][]byte, len(keys))
	for id, k := range keys {
		id = strings.TrimSpace(id)
		if id == "" || strings.Contains(id, ":") {
			return nil, fmt.Errorf("invalid key id %q", id)
		}
		if len(k) != 16 && len(k) != 24 && len(k) != 32 {
			return nil, fmt.Errorf("key %q has invalid AES length %d", id, len(k))
		}
		buf := make([]byte, len(k))
		copy(buf, k)
		copied[id] = buf
	}
	if _, ok := copied[primaryID]; !ok {
		return nil, fmt.Errorf("primary key id %q not found in keyring", primaryID)
	}
	legID := primaryID
	if len(legacyID) > 0 && strings.TrimSpace(legacyID[0]) != "" {
		legID = strings.TrimSpace(legacyID[0])
		if _, ok := copied[legID]; !ok {
			return nil, fmt.Errorf("legacy key id %q not found in keyring", legID)
		}
	}
	return &Keyring{primaryID: primaryID, legacyID: legID, keys: copied}, nil
}

// PrimaryID returns the active key version identifier used for new encryptions.
func (kr *Keyring) PrimaryID() string { return kr.primaryID }

// Encrypt seals plaintext using the primary key and prefixes the ciphertext with "<primaryID>:".
func (kr *Keyring) Encrypt(plaintext []byte) (string, error) {
	enc, err := EncryptAESGCM(kr.keys[kr.primaryID], plaintext)
	if err != nil {
		return "", err
	}
	return kr.primaryID + ":" + enc, nil
}

// Decrypt opens either a version-prefixed ciphertext ("<keyID>:<base64>") or a legacy unprefixed ciphertext.
func (kr *Keyring) Decrypt(encoded string) ([]byte, error) {
	if idx := strings.IndexByte(encoded, ':'); idx > 0 {
		keyID := encoded[:idx]
		payload := encoded[idx+1:]
		key, ok := kr.keys[keyID]
		if !ok {
			return nil, fmt.Errorf("unknown encryption key version %q", keyID)
		}
		return DecryptAESGCM(key, payload)
	}
	// Legacy unprefixed base64(nonce||ct): try legacy key first, then primary key.
	plain, err := DecryptAESGCM(kr.keys[kr.legacyID], encoded)
	if err == nil {
		return plain, nil
	}
	if kr.primaryID != kr.legacyID {
		if plain2, err2 := DecryptAESGCM(kr.keys[kr.primaryID], encoded); err2 == nil {
			return plain2, nil
		}
	}
	return nil, err
}

// RandomHex generates n random bytes encoded as 2*n hex characters using crypto/rand.
func RandomHex(n int) (string, error) {
	b := make([]byte, n)
	if _, err := io.ReadFull(rand.Reader, b); err != nil {
		return "", err
	}
	return hex.EncodeToString(b), nil
}

// SignHMACSHA256 returns hex(HMAC-SHA256(secret, payload)).
func SignHMACSHA256(secret, payload []byte) string {
	mac := hmac.New(sha256.New, secret)
	mac.Write(payload)
	return hex.EncodeToString(mac.Sum(nil))
}

// VerifyHMACSHA256 checks a hex-encoded HMAC-SHA256 signature in constant time (case-insensitive hex).
func VerifyHMACSHA256(secret, payload []byte, expectedHex string) bool {
	expected, err := hex.DecodeString(strings.TrimSpace(expectedHex))
	if err != nil {
		return false
	}
	mac := hmac.New(sha256.New, secret)
	mac.Write(payload)
	return hmac.Equal(mac.Sum(nil), expected)
}

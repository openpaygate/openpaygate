package chain

import (
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"math/big"
	"strconv"
	"strings"

	"filippo.io/edwards25519"
	"golang.org/x/crypto/sha3"
)

const base58Alphabet = "123456789ABCDEFGHJKLMNPQRSTUVWXYZabcdefghijkmnopqrstuvwxyz"

var (
	base58DecodeMap [256]int8
	// Solana well-known program IDs for deterministic ATA derivation (initialized in init).
	SolanaTokenProgramID     [32]byte
	SolanaToken2022ProgramID [32]byte
	SolanaATAProgramID       [32]byte
)

func init() {
	for i := range base58DecodeMap {
		base58DecodeMap[i] = -1
	}
	for i := 0; i < len(base58Alphabet); i++ {
		base58DecodeMap[base58Alphabet[i]] = int8(i)
	}
	SolanaTokenProgramID = MustParseSolanaPubkey("TokenkegQfeZyiNwAJbNbGKPFXCWuBvf9Ss623VQ5DA")
	SolanaToken2022ProgramID = MustParseSolanaPubkey("TokenzQdBNbLqP5VEhdkAS6EPFLC1PHnBqCXEpPxuEb")
	SolanaATAProgramID = MustParseSolanaPubkey("ATokenGPvbdGVxr1b2hvZbsiqW5xWH25efTNsLJA8knL")
}

// IsHexAddress returns true if s is a valid 20-byte hex EVM address (with or without 0x prefix).
func IsHexAddress(s string) bool {
	s = strings.TrimSpace(s)
	if len(s) >= 2 && (s[:2] == "0x" || s[:2] == "0X") {
		s = s[2:]
	}
	if len(s) != 40 {
		return false
	}
	for i := 0; i < 40; i++ {
		c := s[i]
		if !((c >= '0' && c <= '9') || (c >= 'a' && c <= 'f') || (c >= 'A' && c <= 'F')) {
			return false
		}
	}
	return true
}

// ChecksumEVMAddress validates and formats an EVM address using EIP-55 checksum casing.
func ChecksumEVMAddress(s string) (string, error) {
	trimmed := strings.TrimSpace(s)
	if !IsHexAddress(trimmed) {
		return "", fmt.Errorf("invalid EVM address: %s", s)
	}
	rawHex := strings.ToLower(strings.TrimPrefix(strings.TrimPrefix(trimmed, "0x"), "0X"))
	h := sha3.NewLegacyKeccak256()
	h.Write([]byte(rawHex))
	hash := h.Sum(nil)

	var out [42]byte
	out[0], out[1] = '0', 'x'
	for i := 0; i < 40; i++ {
		c := rawHex[i]
		if c >= 'a' && c <= 'f' {
			nibble := hash[i/2]
			if i%2 == 0 {
				nibble >>= 4
			} else {
				nibble &= 0x0f
			}
			if nibble >= 8 {
				c -= 32 // uppercase
			}
		}
		out[i+2] = c
	}
	return string(out[:]), nil
}

// PadEVMAddressTopic validates an EVM address and returns its 32-byte 0x-prefixed log topic.
func PadEVMAddressTopic(addr string) (string, error) {
	trimmed := strings.TrimSpace(addr)
	if !IsHexAddress(trimmed) {
		return "", fmt.Errorf("invalid EVM address for topic: %s", addr)
	}
	rawHex := strings.ToLower(strings.TrimPrefix(strings.TrimPrefix(trimmed, "0x"), "0X"))
	return "0x000000000000000000000000" + rawHex, nil
}

// UnpadEVMAddressTopic extracts a checksummed EVM address from a 32-byte log topic.
func UnpadEVMAddressTopic(topic string) (string, error) {
	trimmed := strings.TrimSpace(topic)
	rawHex := strings.TrimPrefix(strings.TrimPrefix(trimmed, "0x"), "0X")
	if len(rawHex) < 40 {
		return "", fmt.Errorf("invalid EVM topic length: %s", topic)
	}
	return ChecksumEVMAddress("0x" + rawHex[len(rawHex)-40:])
}

// NormalizeEVMHash returns a lowercase 0x-prefixed 32-byte hex hash.
func NormalizeEVMHash(s string) string {
	rawHex := strings.ToLower(strings.TrimPrefix(strings.TrimPrefix(strings.TrimSpace(s), "0x"), "0X"))
	if len(rawHex) > 64 {
		rawHex = rawHex[len(rawHex)-64:]
	}
	if len(rawHex) < 64 {
		rawHex = strings.Repeat("0", 64-len(rawHex)) + rawHex
	}
	return "0x" + rawHex
}

// DecodeHexBytes decodes a 0x-prefixed (or raw) hex string into bytes.
func DecodeHexBytes(s string) ([]byte, error) {
	raw := strings.TrimPrefix(strings.TrimPrefix(strings.TrimSpace(s), "0x"), "0X")
	if len(raw)%2 == 1 {
		raw = "0" + raw
	}
	return hex.DecodeString(raw)
}

// DecodeHexUint64 decodes a 0x-prefixed hex quantity into uint64.
func DecodeHexUint64(s string) (uint64, error) {
	trimmed := strings.TrimSpace(s)
	if !strings.HasPrefix(trimmed, "0x") && !strings.HasPrefix(trimmed, "0X") {
		return 0, fmt.Errorf("hex string missing 0x prefix: %q", s)
	}
	body := trimmed[2:]
	if body == "" {
		return 0, fmt.Errorf("empty hex quantity")
	}
	return strconv.ParseUint(body, 16, 64)
}

// Base58Encode encodes raw bytes to a Base58 string.
func Base58Encode(input []byte) string {
	if len(input) == 0 {
		return ""
	}
	var zeros int
	for zeros < len(input) && input[zeros] == 0 {
		zeros++
	}
	size := (len(input)-zeros)*138/100 + 1
	buf := make([]byte, size)
	var length int
	for _, b := range input[zeros:] {
		carry := int(b)
		i := 0
		for j := size - 1; (carry != 0 || i < length) && j >= 0; j, i = j-1, i+1 {
			carry += 256 * int(buf[j])
			buf[j] = byte(carry % 58)
			carry /= 58
		}
		length = i
	}
	start := size - length
	for start < size && buf[start] == 0 {
		start++
	}
	out := make([]byte, zeros+(size-start))
	for i := 0; i < zeros; i++ {
		out[i] = '1'
	}
	for i, b := range buf[start:] {
		out[zeros+i] = base58Alphabet[b]
	}
	return string(out)
}

// Base58Decode decodes a Base58 string into raw bytes.
func Base58Decode(s string) ([]byte, error) {
	if len(s) == 0 {
		return nil, errors.New("empty base58 string")
	}
	var zeros int
	for zeros < len(s) && s[zeros] == '1' {
		zeros++
	}
	size := len(s)*733/1000 + 1
	buf := make([]byte, size)
	var length int
	for i := zeros; i < len(s); i++ {
		ch := base58DecodeMap[s[i]]
		if ch < 0 {
			return nil, fmt.Errorf("invalid base58 char %q", s[i])
		}
		carry := int(ch)
		j := 0
		for k := size - 1; (carry != 0 || j < length) && k >= 0; k, j = k-1, j+1 {
			carry += 58 * int(buf[k])
			buf[k] = byte(carry % 256)
			carry /= 256
		}
		length = j
	}
	start := size - length
	for start < size && buf[start] == 0 {
		start++
	}
	out := make([]byte, zeros+(size-start))
	copy(out[zeros:], buf[start:])
	return out, nil
}

// Base58CheckEncode encodes version + payload with a 4-byte double-SHA256 checksum.
func Base58CheckEncode(payload []byte, version byte) string {
	buf := make([]byte, 1+len(payload)+4)
	buf[0] = version
	copy(buf[1:], payload)
	first := sha256.Sum256(buf[:1+len(payload)])
	second := sha256.Sum256(first[:])
	copy(buf[1+len(payload):], second[:4])
	return Base58Encode(buf)
}

// Base58CheckDecode decodes and verifies a Base58Check string, returning payload and version.
func Base58CheckDecode(s string) ([]byte, byte, error) {
	raw, err := Base58Decode(s)
	if err != nil || len(raw) < 5 {
		return nil, 0, errors.New("invalid base58check encoding")
	}
	data := raw[:len(raw)-4]
	csum := raw[len(raw)-4:]
	first := sha256.Sum256(data)
	second := sha256.Sum256(first[:])
	if second[0] != csum[0] || second[1] != csum[1] || second[2] != csum[2] || second[3] != csum[3] {
		return nil, 0, errors.New("base58check checksum mismatch")
	}
	return data[1:], data[0], nil
}

// ParseSolanaPubkey validates and decodes a 32-byte Base58 Solana public key.
func ParseSolanaPubkey(s string) ([32]byte, error) {
	var pk [32]byte
	trimmed := strings.TrimSpace(s)
	raw, err := Base58Decode(trimmed)
	if err != nil || len(raw) != 32 {
		return pk, fmt.Errorf("invalid Solana address: %s", s)
	}
	copy(pk[:], raw)
	return pk, nil
}

// MustParseSolanaPubkey parses a constant Solana public key or panics.
func MustParseSolanaPubkey(s string) [32]byte {
	pk, err := ParseSolanaPubkey(s)
	if err != nil {
		panic(err)
	}
	return pk
}

// FormatSolanaPubkey encodes a 32-byte Solana public key to Base58.
func FormatSolanaPubkey(pk [32]byte) string {
	return Base58Encode(pk[:])
}

// DeriveSolanaATA deterministically derives the Associated Token Account PDA offline,
// eliminating getTokenAccountsByOwner RPC calls for standard SPL and Token-2022 accounts.
func DeriveSolanaATA(owner, mint, tokenProgram [32]byte) ([32]byte, error) {
	var pda [32]byte
	const marker = "ProgramDerivedAddress"
	h := sha256.New()
	for bump := 255; bump >= 0; bump-- {
		h.Reset()
		h.Write(owner[:])
		h.Write(tokenProgram[:])
		h.Write(mint[:])
		h.Write([]byte{byte(bump)})
		h.Write(SolanaATAProgramID[:])
		h.Write([]byte(marker))
		sum := h.Sum(nil)
		// Valid PDA must NOT lie on the Ed25519 curve.
		if _, err := new(edwards25519.Point).SetBytes(sum); err != nil {
			copy(pda[:], sum)
			return pda, nil
		}
	}
	return pda, errors.New("unable to derive valid Solana ATA PDA")
}

// ParseHexBigInt parses a 0x-prefixed hex string into a *big.Int.
func ParseHexBigInt(s string) (*big.Int, error) {
	raw := strings.TrimPrefix(strings.TrimPrefix(strings.TrimSpace(s), "0x"), "0X")
	if raw == "" {
		return big.NewInt(0), nil
	}
	v, ok := new(big.Int).SetString(raw, 16)
	if !ok {
		return nil, fmt.Errorf("invalid hex integer: %q", s)
	}
	return v, nil
}

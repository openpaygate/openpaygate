package chain

import "testing"

func TestGetTokenUSDTAlias(t *testing.T) {
	for _, cid := range []string{"polygon", "arbitrum"} {
		cm, tm, err := GetToken(cid, "USDT")
		if err != nil {
			t.Fatalf("expected USDT alias on %s to succeed, got error: %v", cid, err)
		}
		if cm.ID != cid || tm.Symbol != "USDT0" {
			t.Fatalf("unexpected token resolution on %s: %+v %+v", cid, cm.ID, tm.Symbol)
		}
	}
}

func TestListChainsAndExplorerTokenURL(t *testing.T) {
	chains := ListChains()
	if len(chains) < 7 {
		t.Fatalf("expected at least 7 chains, got %d", len(chains))
	}
	for _, cm := range chains {
		if cm.TokenStandard == "" {
			t.Fatalf("chain %s missing TokenStandard", cm.ID)
		}
		if cm.ExplorerTokenBaseURL == "" {
			t.Fatalf("chain %s missing ExplorerTokenBaseURL", cm.ID)
		}
		for sym, tm := range cm.Tokens {
			if u := cm.ExplorerTokenURL(tm.ContractAddress); u == "" {
				t.Fatalf("chain %s token %s produced empty ExplorerTokenURL", cm.ID, sym)
			}
		}
	}
}

func TestSolanaRegistryAndNormalizeAddress(t *testing.T) {
	cm, usdc, err := GetToken("solana", "USDC")
	if err != nil {
		t.Fatalf("expected solana USDC, got err: %v", err)
	}
	if cm.Family != FamilySolana || cm.TokenStandard != "SPL" || usdc.Decimals != 6 {
		t.Fatalf("unexpected solana USDC meta: cm=%+v tm=%+v", cm, usdc)
	}
	_, usdt, err := GetToken("solana", "USDT")
	if err != nil || usdt.Decimals != 6 {
		t.Fatalf("expected solana USDT, got tm=%+v err=%v", usdt, err)
	}

	validAddrs := []string{
		"EPjFWdd5AufqSSqeM2qN1xzybapC8G4wEGGkZwyTDt1v",
		"Es9vMFrzaCERmJfrF4H2FYD4KCoNkY11McCe8BenwNYB",
		"So11111111111111111111111111111111111111112",
		"11111111111111111111111111111111",
	}
	for _, a := range validAddrs {
		got, err := NormalizeAddress("solana", "  "+a+"  ")
		if err != nil || got != a {
			t.Fatalf("expected valid Solana address %q, got %q err=%v", a, got, err)
		}
	}

	invalidAddrs := []string{
		"",
		"0x55d398326f99059ff775485246999027b3197955",
		"TR7NHqjeKQxGTCi8q8ZY4pL8otSzgjLj6t", // 25 bytes decoded, not 32
		"EPjFWdd5AufqSSqeM2qN1xzybapC8G4wEGGkZwyTDt0O", // invalid Base58 chars 0, O
		"zzzzzzzzzzzzzzzzzzzzzzzzzzzzzzzzzzzzzzzzzzzz", // overflows 32 bytes
		"111111111111111111111111111111111",            // 33 zero bytes
	}
	for _, a := range invalidAddrs {
		if _, err := NormalizeAddress("solana", a); err == nil {
			t.Fatalf("expected invalid Solana address %q to fail", a)
		}
	}
}

func TestNormalizeAddress_EVMAndTronLibraries(t *testing.T) {
	// EVM: lowercase, uppercase, and mixed-case inputs must all normalize to canonical EIP-55 checksum.
	const wantEIP55 = "0x833589fCD6eDb6E08f4c7C32D4f71b54bdA02913"
	for _, in := range []string{
		"0x833589fcd6edb6e08f4c7c32d4f71b54bda02913",
		"0x833589FCD6EDB6E08F4C7C32D4F71B54BDA02913",
		"  0x833589fCD6eDb6E08f4c7C32D4f71b54bdA02913  ",
	} {
		got, err := NormalizeAddress("base", in)
		if err != nil || got != wantEIP55 {
			t.Fatalf("EVM NormalizeAddress(%q) = %q, err=%v; want %q", in, got, err, wantEIP55)
		}
	}
	for _, bad := range []string{"0x1234", "0xZZZZZZZZZZZZZZZZZZZZZZZZZZZZZZZZZZZZZZZZ", "not-an-address"} {
		if _, err := NormalizeAddress("base", bad); err == nil {
			t.Fatalf("expected invalid EVM address %q to fail", bad)
		}
	}

	// Tron: valid Base58Check passes with exact case; tampered case or checksum fails.
	const validTron = "TR7NHqjeKQxGTCi8q8ZY4pL8otSzgjLj6t"
	got, err := NormalizeAddress("tron", " "+validTron+" ")
	if err != nil || got != validTron {
		t.Fatalf("Tron NormalizeAddress(%q) = %q, err=%v", validTron, got, err)
	}
	for _, bad := range []string{
		"tr7NHqjeKQxGTCi8q8ZY4pL8otSzgjLj6t", // wrong case -> checksum mismatch
		"TR7NHqjeKQxGTCi8q8ZY4pL8otSzgjLj6u", // tampered last char -> checksum mismatch
		"T111111111111111111111111111111111", // invalid checksum
	} {
		if _, err := NormalizeAddress("tron", bad); err == nil {
			t.Fatalf("expected invalid Tron Base58Check address %q to fail", bad)
		}
	}
}

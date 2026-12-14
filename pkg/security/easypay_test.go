package security

import (
	"net/url"
	"testing"
)

func TestBuildEasyPaySignedURL_PreservesQueryAndVerifiesMD5(t *testing.T) {
	secret := "ep_secret_123"
	signed, err := BuildEasyPaySignedURL("https://shop.example.com/notify?source=opg", url.Values{
		"pid":          {"pk_test"},
		"trade_no":     {"ord_001"},
		"out_trade_no": {"M-100"},
		"type":         {"usdt"},
		"name":         {"VIP Plan"},
		"money":        {"19.90"},
		"trade_status": {"TRADE_SUCCESS"},
	}, secret)
	if err != nil {
		t.Fatalf("build signed url: %v", err)
	}

	parsed, err := url.Parse(signed)
	if err != nil {
		t.Fatalf("parse signed url: %v", err)
	}
	q := parsed.Query()
	if q.Get("source") != "opg" {
		t.Fatalf("expected existing query param preserved")
	}
	if q.Get("sign_type") != "MD5" {
		t.Fatalf("expected sign_type=MD5, got %s", q.Get("sign_type"))
	}
	expected := ComputeEasyPayMD5(q, secret)
	if q.Get("sign") != expected {
		t.Fatalf("signature mismatch: got %s want %s", q.Get("sign"), expected)
	}
}

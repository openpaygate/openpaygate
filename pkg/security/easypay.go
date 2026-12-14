package security

import (
	"crypto/md5"
	"encoding/hex"
	"encoding/json"
	"net/url"
	"sort"
	"strings"
)

const EasyPayProtocol = "easypay"

// EasyPayOrderMeta is persisted in Order.MetadataJSON for orders created via /easypay/*.
type EasyPayOrderMeta struct {
	Protocol string `json:"_protocol"`
	Type     string `json:"easypay_type,omitempty"`
	Name     string `json:"easypay_name,omitempty"`
	Money    string `json:"easypay_money,omitempty"`
	Param    string `json:"easypay_param,omitempty"`
}

// ParseEasyPayMeta parses Order.MetadataJSON and reports whether the order uses the EasyPay protocol.
func ParseEasyPayMeta(metadataJSON string) (*EasyPayOrderMeta, bool) {
	if strings.TrimSpace(metadataJSON) == "" {
		return nil, false
	}
	var m EasyPayOrderMeta
	if err := json.Unmarshal([]byte(metadataJSON), &m); err != nil {
		return nil, false
	}
	if m.Protocol != EasyPayProtocol {
		return nil, false
	}
	return &m, true
}

// ComputeEasyPayMD5 computes the canonical EasyPay MD5 signature over non-empty query/form params
// excluding "sign" and "sign_type".
func ComputeEasyPayMD5(values url.Values, secret string) string {
	keys := make([]string, 0, len(values))
	for k, vals := range values {
		if k == "sign" || k == "sign_type" || len(vals) == 0 || vals[0] == "" {
			continue
		}
		keys = append(keys, k)
	}
	sort.Strings(keys)

	var sb strings.Builder
	for i, k := range keys {
		if i > 0 {
			sb.WriteByte('&')
		}
		sb.WriteString(k)
		sb.WriteByte('=')
		sb.WriteString(values.Get(k))
	}
	sb.WriteString(secret)
	sum := md5.Sum([]byte(sb.String()))
	return hex.EncodeToString(sum[:])
}

// BuildEasyPaySignedURL appends canonical EasyPay callback/return parameters and MD5 signature
// to baseURL while preserving any existing query parameters on baseURL.
func BuildEasyPaySignedURL(baseURL string, params url.Values, secret string) (string, error) {
	u, err := url.Parse(strings.TrimSpace(baseURL))
	if err != nil {
		return "", err
	}
	q := u.Query()
	for k, vals := range params {
		if len(vals) > 0 && vals[0] != "" {
			q.Set(k, vals[0])
		}
	}
	sign := ComputeEasyPayMD5(q, secret)
	q.Set("sign", sign)
	q.Set("sign_type", "MD5")
	u.RawQuery = q.Encode()
	return u.String(), nil
}

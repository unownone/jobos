package httpapi

import (
	"crypto/hmac"
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"errors"
	"os"
	"strings"
	"time"
)

const resumeReceiptTTL = 120 * time.Second

// verifyResumeReceipt validates a short-lived, provider-signed resume transfer receipt.
func verifyResumeReceipt(token, issuer, audience, subject, transfer, nonce, draftID string, revision int, digest string) error {
	invalid := errors.New("invalid resume receipt")
	secret := []byte(os.Getenv("JOBOS_RESUME_TRANSFER_SECRET"))
	if len(secret) < 32 || token == "" || issuer == "" || audience == "" || subject == "" || transfer == "" || nonce == "" || draftID == "" || revision < 0 || !isLowerHexDigest(digest) {
		return invalid
	}
	parts := strings.Split(token, ".")
	if len(parts) != 3 || parts[0] == "" || parts[1] == "" || parts[2] == "" {
		return invalid
	}
	decode := base64.RawURLEncoding.Strict()
	headerBytes, err := decode.DecodeString(parts[0])
	if err != nil {
		return invalid
	}
	var header map[string]json.RawMessage
	if json.Unmarshal(headerBytes, &header) != nil || !onlyExpected(header, "alg", "typ") {
		return invalid
	}
	var alg, typ string
	if json.Unmarshal(header["alg"], &alg) != nil || alg != "HS256" || json.Unmarshal(header["typ"], &typ) != nil || typ != "JWT" {
		return invalid
	}
	sig, err := decode.DecodeString(parts[2])
	if err != nil {
		return invalid
	}
	mac := hmac.New(sha256.New, secret)
	_, _ = mac.Write([]byte(parts[0] + "." + parts[1]))
	if !hmac.Equal(sig, mac.Sum(nil)) {
		return invalid
	}
	payload, err := decode.DecodeString(parts[1])
	if err != nil {
		return invalid
	}
	var claims map[string]json.RawMessage
	if json.Unmarshal(payload, &claims) != nil {
		return invalid
	}
	var iss, aud, sub, jti, claimDraft, claimDigest, claimNonce string
	if readString(claims, "iss", &iss) != nil || iss != issuer ||
		readString(claims, "aud", &aud) != nil || aud != audience ||
		readString(claims, "sub", &sub) != nil || sub != subject ||
		readString(claims, "jti", &jti) != nil || jti != transfer ||
		readString(claims, "draftId", &claimDraft) != nil || claimDraft != draftID ||
		readString(claims, "digest", &claimDigest) != nil || claimDigest != digest ||
		readString(claims, "nonce", &claimNonce) != nil || claimNonce != nonce {
		return invalid
	}
	// Decode to a number exactly and compare it to the requested revision.
	var revisionJSON interface{}
	decoder := json.NewDecoder(strings.NewReader(string(payload)))
	decoder.UseNumber()
	if decoder.Decode(&revisionJSON) != nil {
		return invalid
	}
	object, ok := revisionJSON.(map[string]interface{})
	if !ok {
		return invalid
	}
	num, ok := object["revisionId"].(json.Number)
	if !ok {
		return invalid
	}
	n, err := num.Int64()
	if err != nil || n != int64(revision) {
		return invalid
	}
	var iat, exp json.Number
	if raw, ok := claims["iat"]; !ok || json.Unmarshal(raw, &iat) != nil {
		return invalid
	}
	if raw, ok := claims["exp"]; !ok || json.Unmarshal(raw, &exp) != nil {
		return invalid
	}
	issuedAt, err := iat.Int64()
	if err != nil {
		return invalid
	}
	expiresAt, err := exp.Int64()
	if err != nil || expiresAt-issuedAt != int64(resumeReceiptTTL.Seconds()) {
		return invalid
	}
	now := time.Now().Unix()
	if issuedAt > now || expiresAt <= now {
		return invalid
	}
	return nil
}

func readString(claims map[string]json.RawMessage, key string, out *string) error {
	raw, ok := claims[key]
	if !ok || json.Unmarshal(raw, out) != nil || *out == "" {
		return errors.New("missing string claim")
	}
	return nil
}

func onlyExpected(m map[string]json.RawMessage, expected ...string) bool {
	if len(m) != len(expected) {
		return false
	}
	for _, key := range expected {
		if _, ok := m[key]; !ok {
			return false
		}
	}
	return true
}

func isLowerHexDigest(s string) bool {
	if len(s) != sha256.Size*2 {
		return false
	}
	for _, c := range s {
		if !(c >= '0' && c <= '9') && !(c >= 'a' && c <= 'f') {
			return false
		}
	}
	return true
}

package httpapi

import (
	"crypto/hmac"
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"os"
	"testing"
	"time"
)

func makeResumeReceipt(t *testing.T, secret []byte, claims map[string]interface{}, alg string) string {
	t.Helper()
	header, _ := json.Marshal(map[string]string{"alg": alg, "typ": "JWT"})
	payload, err := json.Marshal(claims)
	if err != nil {
		t.Fatal(err)
	}
	enc := base64.RawURLEncoding
	input := enc.EncodeToString(header) + "." + enc.EncodeToString(payload)
	mac := hmac.New(sha256.New, secret)
	_, _ = mac.Write([]byte(input))
	return fmt.Sprintf("%s.%s", input, enc.EncodeToString(mac.Sum(nil)))
}

func validResumeReceiptClaims(now time.Time) map[string]interface{} {
	return map[string]interface{}{
		"iss": "https://provider.example", "aud": "https://app.example", "sub": "firebase-uid",
		"jti": "transfer-123", "draftId": "draft-456", "revisionId": 7,
		"digest": "aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa", "nonce": "nonce-789",
		"iat": now.Unix(), "exp": now.Add(resumeReceiptTTL).Unix(),
	}
}

func TestVerifyResumeReceipt(t *testing.T) {
	secret := []byte("01234567890123456789012345678901")
	t.Setenv("JOBOS_RESUME_TRANSFER_SECRET", string(secret))
	claims := validResumeReceiptClaims(time.Now())
	token := makeResumeReceipt(t, secret, claims, "HS256")
	if err := verifyResumeReceipt(token, "https://provider.example", "https://app.example", "firebase-uid", "transfer-123", "nonce-789", "draft-456", 7, claims["digest"].(string)); err != nil {
		t.Fatalf("valid receipt rejected: %v", err)
	}

	for name, mutate := range map[string]func(map[string]interface{}){
		"wrong subject":  func(c map[string]interface{}) { c["sub"] = "other" },
		"wrong audience": func(c map[string]interface{}) { c["aud"] = "other" },
		"wrong transfer": func(c map[string]interface{}) { c["jti"] = "other" },
		"wrong revision": func(c map[string]interface{}) { c["revisionId"] = 8 },
		"uppercase digest": func(c map[string]interface{}) {
			c["digest"] = "AAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAA"
		},
		"expired":    func(c map[string]interface{}) { c["exp"] = time.Now().Add(-time.Second).Unix() },
		"excess ttl": func(c map[string]interface{}) { c["exp"] = c["iat"].(int64) + 121 },
	} {
		t.Run(name, func(t *testing.T) {
			bad := validResumeReceiptClaims(time.Now())
			mutate(bad)
			badToken := makeResumeReceipt(t, secret, bad, "HS256")
			if err := verifyResumeReceipt(badToken, "https://provider.example", "https://app.example", "firebase-uid", "transfer-123", "nonce-789", "draft-456", 7, "aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa"); err == nil {
				t.Fatal("invalid receipt accepted")
			}
		})
	}
}

func TestVerifyResumeReceiptFailsClosed(t *testing.T) {
	secret := []byte("01234567890123456789012345678901")
	claims := validResumeReceiptClaims(time.Now())
	valid := makeResumeReceipt(t, secret, claims, "HS256")
	for name, configure := range map[string]func(){
		"missing secret": func() { _ = os.Unsetenv("JOBOS_RESUME_TRANSFER_SECRET") },
		"short secret":   func() { _ = os.Setenv("JOBOS_RESUME_TRANSFER_SECRET", "short") },
	} {
		t.Run(name, func(t *testing.T) {
			t.Setenv("JOBOS_RESUME_TRANSFER_SECRET", string(secret))
			configure()
			if err := verifyResumeReceipt(valid, "https://provider.example", "https://app.example", "firebase-uid", "transfer-123", "nonce-789", "draft-456", 7, claims["digest"].(string)); err == nil {
				t.Fatal("receipt accepted without a valid secret")
			}
		})
	}
	t.Setenv("JOBOS_RESUME_TRANSFER_SECRET", string(secret))
	if err := verifyResumeReceipt(makeResumeReceipt(t, secret, claims, "none"), "https://provider.example", "https://app.example", "firebase-uid", "transfer-123", "nonce-789", "draft-456", 7, claims["digest"].(string)); err == nil {
		t.Fatal("non-HS256 receipt accepted")
	}
}

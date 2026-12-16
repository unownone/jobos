package httpapi

import (
	"context"
	"crypto"
	"crypto/rand"
	"crypto/rsa"
	"crypto/x509"
	"crypto/x509/pkix"
	"encoding/base64"
	"encoding/json"
	"encoding/pem"
	"fmt"
	"math/big"
	"net/http"
	"strings"
	"testing"
	"time"
)

type certRoundTripper struct{ body string }

func (rt certRoundTripper) RoundTrip(*http.Request) (*http.Response, error) {
	return &http.Response{StatusCode: 200, Header: http.Header{"Cache-Control": []string{"max-age=3600"}}, Body: ioNopCloser{strings.NewReader(rt.body)}}, nil
}

type ioNopCloser struct{ *strings.Reader }

func (ioNopCloser) Close() error { return nil }

func TestVerifyFirebaseToken(t *testing.T) {
	key, err := rsa.GenerateKey(rand.Reader, 2048)
	if err != nil {
		t.Fatal(err)
	}
	now := time.Now().Unix()
	der, err := x509.CreateCertificate(rand.Reader, &x509.Certificate{SerialNumber: big.NewInt(1), Subject: pkix.Name{CommonName: "securetoken"}, NotBefore: time.Now().Add(-time.Hour), NotAfter: time.Now().Add(time.Hour), KeyUsage: x509.KeyUsageDigitalSignature}, &x509.Certificate{SerialNumber: big.NewInt(1), Subject: pkix.Name{CommonName: "securetoken"}, NotBefore: time.Now().Add(-time.Hour), NotAfter: time.Now().Add(time.Hour), KeyUsage: x509.KeyUsageDigitalSignature}, &key.PublicKey, key)
	if err != nil {
		t.Fatal(err)
	}
	firebaseCerts.Lock()
	oldKeys, oldExp := firebaseCerts.keys, firebaseCerts.expires
	firebaseCerts.keys = nil
	firebaseCerts.Unlock()
	oldClient := firebaseHTTPClient
	firebaseHTTPClient = &http.Client{Transport: certRoundTripper{body: fmt.Sprintf(`{"test-key":%q}`, pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: der}))}}
	t.Cleanup(func() {
		firebaseHTTPClient = oldClient
		firebaseCerts.Lock()
		firebaseCerts.keys = oldKeys
		firebaseCerts.expires = oldExp
		firebaseCerts.Unlock()
	})
	claims := map[string]any{"iss": "https://securetoken.google.com/demo", "aud": "demo", "sub": "uid-1", "iat": now - 15, "exp": now + 300, "auth_time": now - 20, "email": "a@example.com", "email_verified": true, "firebase": map[string]any{"sign_in_provider": "google.com"}}
	token := makeFirebaseTestToken(t, key, claims)
	uid, email, err := verifyFirebaseToken(context.Background(), "demo", token)
	if err != nil || uid != "uid-1" || email != "a@example.com" {
		t.Fatalf("valid token: uid=%q email=%q err=%v", uid, email, err)
	}
	for name, change := range map[string]func(map[string]any){"wrong project": func(c map[string]any) { c["aud"] = "other" }, "unverified email": func(c map[string]any) { c["email_verified"] = false }, "stale auth": func(c map[string]any) { c["auth_time"] = now - 301 }, "wrong provider": func(c map[string]any) { c["firebase"].(map[string]any)["sign_in_provider"] = "password" }} {
		t.Run(name, func(t *testing.T) {
			c := map[string]any{}
			for k, v := range claims {
				c[k] = v
			}
			c["firebase"] = map[string]any{"sign_in_provider": "google.com"}
			change(c)
			if _, _, err := verifyFirebaseToken(context.Background(), "demo", makeFirebaseTestToken(t, key, c)); err == nil {
				t.Fatal("expected rejection")
			}
		})
	}
	t.Run("bad signature", func(t *testing.T) {
		i := strings.LastIndexByte(token, '.') + 1
		altered := token[:i] + string(token[i]^1) + token[i+1:]
		if _, _, err := verifyFirebaseToken(context.Background(), "demo", altered); err == nil {
			t.Fatal("expected rejection")
		}
	})
}

func makeFirebaseTestToken(t *testing.T, key *rsa.PrivateKey, claims map[string]any) string {
	t.Helper()
	h, _ := json.Marshal(map[string]string{"alg": "RS256", "kid": "test-key"})
	p, err := json.Marshal(claims)
	if err != nil {
		t.Fatal(err)
	}
	input := base64.RawURLEncoding.EncodeToString(h) + "." + base64.RawURLEncoding.EncodeToString(p)
	sum := crypto.SHA256.New()
	_, _ = sum.Write([]byte(input))
	sig, err := rsa.SignPKCS1v15(rand.Reader, key, crypto.SHA256, sum.Sum(nil))
	if err != nil {
		t.Fatal(err)
	}
	return input + "." + base64.RawURLEncoding.EncodeToString(sig)
}

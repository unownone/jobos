package httpapi

import (
	"context"
	"crypto"
	"crypto/rsa"
	"crypto/sha256"
	"crypto/x509"
	"encoding/base64"
	"encoding/json"
	"encoding/pem"
	"errors"
	"fmt"
	"io"
	"net/http"
	"strconv"
	"strings"
	"sync"
	"time"
)

const firebaseCertURL = "https://www.googleapis.com/service_accounts/v1/metadata/x509/securetoken@system.gserviceaccount.com"

var firebaseCerts = struct {
	sync.Mutex
	keys    map[string]*rsa.PublicKey
	expires time.Time
}{}

var firebaseHTTPClient = &http.Client{Timeout: 5 * time.Second}

type firebaseClaims struct {
	Issuer        string `json:"iss"`
	Audience      string `json:"aud"`
	Subject       string `json:"sub"`
	AuthTime      int64  `json:"auth_time"`
	IssuedAt      int64  `json:"iat"`
	Expires       int64  `json:"exp"`
	Email         string `json:"email"`
	EmailVerified bool   `json:"email_verified"`
	Firebase      struct {
		SignInProvider string `json:"sign_in_provider"`
	} `json:"firebase"`
}

func verifyFirebaseToken(ctx context.Context, projectID, token string) (string, string, error) {
	bad := func() (string, string, error) { return "", "", errors.New("invalid Firebase ID token") }
	parts := strings.Split(token, ".")
	if len(parts) != 3 || projectID == "" {
		return bad()
	}
	headerBytes, err := base64.RawURLEncoding.DecodeString(parts[0])
	if err != nil {
		return bad()
	}
	var header struct {
		Alg string `json:"alg"`
		Kid string `json:"kid"`
	}
	if json.Unmarshal(headerBytes, &header) != nil || header.Alg != "RS256" || header.Kid == "" {
		return bad()
	}
	claimsBytes, err := base64.RawURLEncoding.DecodeString(parts[1])
	if err != nil {
		return bad()
	}
	var c firebaseClaims
	if json.Unmarshal(claimsBytes, &c) != nil {
		return bad()
	}
	if c.Issuer != "https://securetoken.google.com/"+projectID || c.Audience != projectID || c.Subject == "" || len(c.Subject) > 128 || strings.TrimSpace(c.Email) == "" || !c.EmailVerified || c.Firebase.SignInProvider != "google.com" {
		return bad()
	}
	now := time.Now().Unix()
	if c.IssuedAt <= 0 || c.IssuedAt > now+60 || c.Expires <= now || c.IssuedAt >= c.Expires || c.AuthTime > now || c.AuthTime < now-300 || c.AuthTime > c.IssuedAt {
		return bad()
	}
	keys, err := getFirebaseCerts(ctx)
	if err != nil {
		return "", "", fmt.Errorf("fetch Firebase signing keys: %w", err)
	}
	key := keys[header.Kid]
	if key == nil {
		return bad()
	}
	sig, err := base64.RawURLEncoding.DecodeString(parts[2])
	if err != nil || len(sig) != key.Size() {
		return bad()
	}
	digest := sha256.Sum256([]byte(parts[0] + "." + parts[1]))
	if rsa.VerifyPKCS1v15(key, crypto.SHA256, digest[:], sig) != nil {
		return bad()
	}
	return c.Subject, c.Email, nil
}

func getFirebaseCerts(ctx context.Context) (map[string]*rsa.PublicKey, error) {
	firebaseCerts.Lock()
	defer firebaseCerts.Unlock()
	if len(firebaseCerts.keys) > 0 && time.Now().Before(firebaseCerts.expires) {
		return firebaseCerts.keys, nil
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, firebaseCertURL, nil)
	if err != nil {
		return nil, err
	}
	resp, err := firebaseHTTPClient.Do(req)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("certificate endpoint returned %s", resp.Status)
	}
	body, err := io.ReadAll(io.LimitReader(resp.Body, 1<<20))
	if err != nil {
		return nil, err
	}
	var certs map[string]string
	if json.Unmarshal(body, &certs) != nil || len(certs) == 0 {
		return nil, errors.New("invalid certificate response")
	}
	keys := make(map[string]*rsa.PublicKey, len(certs))
	for kid, certificate := range certs {
		block, _ := pem.Decode([]byte(certificate))
		if block == nil {
			return nil, errors.New("invalid signing certificate")
		}
		cert, e := x509.ParseCertificate(block.Bytes)
		if e != nil {
			return nil, e
		}
		key, ok := cert.PublicKey.(*rsa.PublicKey)
		if !ok {
			return nil, errors.New("non-RSA signing key")
		}
		keys[kid] = key
	}
	duration := time.Hour
	if v := resp.Header.Get("Cache-Control"); strings.Contains(v, "max-age=") {
		if i := strings.Index(v, "max-age="); i >= 0 {
			s := strings.TrimSpace(strings.Split(v[i+8:], ",")[0])
			if n, e := strconv.Atoi(s); e == nil && n >= 0 {
				duration = time.Duration(n) * time.Second
			}
		}
	}
	firebaseCerts.keys = keys
	firebaseCerts.expires = time.Now().Add(duration)
	return keys, nil
}

package push

import (
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/sha256"
	"crypto/x509"
	"encoding/base64"
	"encoding/json"
	"encoding/pem"
	"math/big"
	"strings"
	"testing"

	"github.com/komari-monitor/komari/database/models"
)

func TestProviderTokenVerifies(t *testing.T) {
	key, _ := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	der, _ := x509.MarshalPKCS8PrivateKey(key)
	p8 := string(pem.EncodeToMemory(&pem.Block{Type: "PRIVATE KEY", Bytes: der}))
	cfg := models.PushConfig{Enabled: true, TeamID: "TEAM123456", KeyID: "KEY1234567", BundleID: "com.example.app", PrivateKey: p8}
	jwt, err := providerToken(cfg)
	if err != nil {
		t.Fatal(err)
	}
	parts := strings.Split(jwt, ".")
	if len(parts) != 3 {
		t.Fatalf("jwt parts = %d", len(parts))
	}
	var header map[string]string
	raw, _ := base64.RawURLEncoding.DecodeString(parts[0])
	_ = json.Unmarshal(raw, &header)
	if header["alg"] != "ES256" || header["kid"] != "KEY1234567" {
		t.Fatalf("header = %v", header)
	}
	sig, _ := base64.RawURLEncoding.DecodeString(parts[2])
	digest := sha256.Sum256([]byte(parts[0] + "." + parts[1]))
	r, s := new(big.Int).SetBytes(sig[:32]), new(big.Int).SetBytes(sig[32:])
	if !ecdsa.Verify(&key.PublicKey, digest[:], r, s) {
		t.Fatal("signature does not verify")
	}
	again, _ := providerToken(cfg)
	if again != jwt {
		t.Fatal("token should be cached")
	}
}

func TestValidation(t *testing.T) {
	if !ValidToken(strings.Repeat("ab", 32)) || ValidToken("xyz") || ValidToken(strings.Repeat("a", 33)) {
		t.Fatal("token validation")
	}
	if _, err := ParsePrivateKey("not a key"); err == nil {
		t.Fatal("expected error for garbage key")
	}
	if !isDeadToken(410, "") || !isDeadToken(400, "BadDeviceToken") || isDeadToken(429, "TooManyRequests") {
		t.Fatal("dead token detection")
	}
	if got := truncateRunes("你好世界", 2); got != "你好…" {
		t.Fatalf("truncate = %q", got)
	}
}

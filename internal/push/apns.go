// Package push 通过 APNs（Apple Push Notification service）把通知推到 Komari iOS 客户端。
//
// 鉴权用 .p8 密钥签发的 ES256 JWT（provider token），走 HTTP/2；不引入第三方依赖。
package push

import (
	"bytes"
	"context"
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/sha256"
	"crypto/tls"
	"crypto/x509"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"encoding/pem"
	"errors"
	"fmt"
	"io"
	"net/http"
	"strings"
	"sync"
	"time"
	"unicode/utf8"

	"github.com/komari-monitor/komari/database/dbcore"
	"github.com/komari-monitor/komari/database/models"
	"gorm.io/gorm"
)

const (
	productionHost  = "https://api.push.apple.com"
	sandboxHost     = "https://api.sandbox.push.apple.com"
	tokenLifetime   = 50 * time.Minute // Apple 要求 20–60 分钟内刷新
	maxBodyRunes    = 1500             // payload 上限 4 KB，正文留足余量
	sendConcurrency = 8
)

var client = &http.Client{
	Timeout: 15 * time.Second,
	Transport: &http.Transport{
		Proxy:               http.ProxyFromEnvironment,
		ForceAttemptHTTP2:   true,
		TLSClientConfig:     &tls.Config{MinVersion: tls.VersionTLS12},
		MaxIdleConnsPerHost: 4,
		IdleConnTimeout:     5 * time.Minute,
	},
}

var (
	tokenMu     sync.Mutex
	cachedToken string
	cachedKey   string
	cachedAt    time.Time
)

// Message 是一条推送。ClientUUID 让客户端点开通知后跳到对应节点。
type Message struct {
	Title      string
	Body       string
	ThreadID   string
	ClientUUID string
}

// Result 是单台设备的发送结果。
type Result struct {
	Token   string `json:"token"`
	Name    string `json:"name"`
	Status  int    `json:"status"`
	Reason  string `json:"reason,omitempty"`
	Removed bool   `json:"removed,omitempty"`
}

// OK 表示 APNs 已接收。
func (r Result) OK() bool { return r.Status == http.StatusOK }

// LoadConfig 读取 APNs 配置；还没保存过时返回零值。
func LoadConfig() (models.PushConfig, error) {
	var cfg models.PushConfig
	err := dbcore.GetDBInstance().First(&cfg, 1).Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return models.PushConfig{ID: 1}, nil
	}
	return cfg, err
}

// SaveConfig 保存 APNs 配置并让缓存的 JWT 失效。
func SaveConfig(cfg models.PushConfig) error {
	cfg.ID = 1
	cfg.UpdatedAt = time.Now()
	if err := dbcore.GetDBInstance().Save(&cfg).Error; err != nil {
		return err
	}
	invalidateToken()
	return nil
}

// Ready 说明配置是否足以发送。
func Ready(cfg models.PushConfig) error {
	switch {
	case !cfg.Enabled:
		return errors.New("APNs push is disabled")
	case cfg.TeamID == "" || cfg.KeyID == "" || cfg.BundleID == "":
		return errors.New("APNs team ID, key ID and bundle ID are required")
	case cfg.PrivateKey == "":
		return errors.New("APNs private key is not set")
	}
	return nil
}

// ParsePrivateKey 解析 .p8 文件内容（PKCS#8 PEM，P-256）。
func ParsePrivateKey(text string) (*ecdsa.PrivateKey, error) {
	block, _ := pem.Decode([]byte(strings.TrimSpace(text)))
	if block == nil {
		return nil, errors.New("APNs key must be the full .p8 file content (-----BEGIN PRIVATE KEY-----)")
	}
	key, err := x509.ParsePKCS8PrivateKey(block.Bytes)
	if err != nil {
		return nil, fmt.Errorf("invalid APNs key: %w", err)
	}
	ec, ok := key.(*ecdsa.PrivateKey)
	if !ok || ec.Curve != elliptic.P256() {
		return nil, errors.New("APNs key must be an ES256 (P-256) key")
	}
	return ec, nil
}

// ValidToken 检查设备 token 是否是十六进制串。
func ValidToken(token string) bool {
	if len(token) < 32 || len(token) > 200 || len(token)%2 != 0 {
		return false
	}
	_, err := hex.DecodeString(token)
	return err == nil
}

func invalidateToken() {
	tokenMu.Lock()
	cachedToken = ""
	tokenMu.Unlock()
}

func providerToken(cfg models.PushConfig) (string, error) {
	sum := sha256.Sum256([]byte(cfg.TeamID + "\x00" + cfg.KeyID + "\x00" + cfg.PrivateKey))
	fingerprint := hex.EncodeToString(sum[:])
	tokenMu.Lock()
	defer tokenMu.Unlock()
	if cachedToken != "" && cachedKey == fingerprint && time.Since(cachedAt) < tokenLifetime {
		return cachedToken, nil
	}
	key, err := ParsePrivateKey(cfg.PrivateKey)
	if err != nil {
		return "", err
	}
	enc := base64.RawURLEncoding
	header, _ := json.Marshal(map[string]string{"alg": "ES256", "kid": cfg.KeyID})
	now := time.Now()
	claims, _ := json.Marshal(map[string]any{"iss": cfg.TeamID, "iat": now.Unix()})
	signingInput := enc.EncodeToString(header) + "." + enc.EncodeToString(claims)
	digest := sha256.Sum256([]byte(signingInput))
	r, s, err := ecdsa.Sign(rand.Reader, key, digest[:])
	if err != nil {
		return "", fmt.Errorf("sign APNs token: %w", err)
	}
	sig := make([]byte, 64)
	r.FillBytes(sig[:32])
	s.FillBytes(sig[32:])
	cachedToken = signingInput + "." + enc.EncodeToString(sig)
	cachedKey = fingerprint
	cachedAt = now
	return cachedToken, nil
}

func truncateRunes(s string, n int) string {
	if utf8.RuneCountInString(s) <= n {
		return s
	}
	runes := []rune(s)
	return string(runes[:n]) + "…"
}

func payload(msg Message) []byte {
	alert := map[string]string{"title": truncateRunes(msg.Title, 200), "body": truncateRunes(msg.Body, maxBodyRunes)}
	aps := map[string]any{"alert": alert, "sound": "default"}
	if msg.ThreadID != "" {
		aps["thread-id"] = msg.ThreadID
	}
	body := map[string]any{"aps": aps}
	if msg.ClientUUID != "" {
		body["client_uuid"] = msg.ClientUUID
	}
	data, _ := json.Marshal(body)
	return data
}

// 这些原因说明 token 已失效或不属于本 App，设备应当删除。
func isDeadToken(status int, reason string) bool {
	if status == http.StatusGone {
		return true
	}
	switch reason {
	case "BadDeviceToken", "Unregistered", "DeviceTokenNotForTopic":
		return true
	}
	return false
}

func sendOne(ctx context.Context, cfg models.PushConfig, jwt string, device models.PushDevice, body []byte) Result {
	result := Result{Token: device.Token, Name: device.Name}
	host := productionHost
	if device.Environment == "development" {
		host = sandboxHost
	}
	topic := device.BundleID
	if topic == "" {
		topic = cfg.BundleID
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, host+"/3/device/"+device.Token, bytes.NewReader(body))
	if err != nil {
		result.Reason = err.Error()
		return result
	}
	req.Header.Set("authorization", "bearer "+jwt)
	req.Header.Set("apns-topic", topic)
	req.Header.Set("apns-push-type", "alert")
	req.Header.Set("apns-priority", "10")
	req.Header.Set("content-type", "application/json")
	resp, err := client.Do(req)
	if err != nil {
		result.Reason = err.Error()
		return result
	}
	defer resp.Body.Close()
	result.Status = resp.StatusCode
	if resp.StatusCode != http.StatusOK {
		var apnsErr struct {
			Reason string `json:"reason"`
		}
		data, _ := io.ReadAll(io.LimitReader(resp.Body, 4096))
		_ = json.Unmarshal(data, &apnsErr)
		result.Reason = apnsErr.Reason
		if result.Reason == "" {
			result.Reason = resp.Status
		}
		if result.Reason == "ExpiredProviderToken" || result.Reason == "InvalidProviderToken" {
			invalidateToken()
		}
	}
	return result
}

// Send 向指定设备发送，失效的 token 会被删除。
func Send(ctx context.Context, cfg models.PushConfig, devices []models.PushDevice, msg Message) ([]Result, error) {
	if err := Ready(cfg); err != nil {
		return nil, err
	}
	if len(devices) == 0 {
		return nil, nil
	}
	jwt, err := providerToken(cfg)
	if err != nil {
		return nil, err
	}
	body := payload(msg)
	results := make([]Result, len(devices))
	sem := make(chan struct{}, sendConcurrency)
	var wg sync.WaitGroup
	for i, device := range devices {
		wg.Add(1)
		sem <- struct{}{}
		go func(i int, device models.PushDevice) {
			defer wg.Done()
			defer func() { <-sem }()
			results[i] = sendOne(ctx, cfg, jwt, device, body)
		}(i, device)
	}
	wg.Wait()
	db := dbcore.GetDBInstance()
	for i := range results {
		if isDeadToken(results[i].Status, results[i].Reason) {
			if err := db.Delete(&models.PushDevice{}, "token = ?", results[i].Token).Error; err == nil {
				results[i].Removed = true
			}
		}
	}
	return results, nil
}

// Broadcast 向所有登记的设备发送。APNs 未启用或没有设备时什么也不做（返回 nil, nil）。
func Broadcast(ctx context.Context, msg Message) ([]Result, error) {
	cfg, err := LoadConfig()
	if err != nil {
		return nil, err
	}
	if !cfg.Enabled {
		return nil, nil
	}
	var devices []models.PushDevice
	if err := dbcore.GetDBInstance().Find(&devices).Error; err != nil {
		return nil, err
	}
	return Send(ctx, cfg, devices, msg)
}

// MaskToken 只显示 token 首尾，用于日志与审计。
func MaskToken(token string) string {
	if len(token) <= 12 {
		return token
	}
	return token[:6] + "…" + token[len(token)-6:]
}

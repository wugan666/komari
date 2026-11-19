package api

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"mime"
	"net/http"
	"strconv"
	"strings"

	"github.com/gin-gonic/gin"
	"github.com/komari-monitor/komari/database/accounts"
)

// Sensitive2FAOptions configures step-up verification behavior for sensitive operations.
type Sensitive2FAOptions struct {
	AllowRecoveryCode bool
	AllowStepUp       bool
}

func requireSensitive2FAMiddleware(opts Sensitive2FAOptions) gin.HandlerFunc {
	return func(c *gin.Context) {
		res, err := VerifySensitive2FAWithOpts(c, opts)
		if err != nil {
			RespondSensitive2FAError(c, err)
			c.Abort()
			return
		}
		// 标记已通过校验，避免 RPC 边界重复校验
		c.Set("sensitive_2fa_verified", true)
		if res != nil && res.Method != "" {
			c.Set("sensitive_2fa_method", res.Method)
		}
		c.Next()
	}
}

func RequireSensitive2FA() gin.HandlerFunc {
	return requireSensitive2FAMiddleware(Sensitive2FAOptions{AllowStepUp: true})
}

func RequireSensitive2FAOrRecovery() gin.HandlerFunc {
	return requireSensitive2FAMiddleware(Sensitive2FAOptions{AllowRecoveryCode: true, AllowStepUp: false})
}

// RequireStrictSensitive2FA requires a fresh 2FA verification (step-up session grant is never accepted).
func RequireStrictSensitive2FA(allowRecoveryCode bool) gin.HandlerFunc {
	return requireSensitive2FAMiddleware(Sensitive2FAOptions{
		AllowRecoveryCode: allowRecoveryCode,
		AllowStepUp:       false,
	})
}

// RespondSensitive2FAError writes a standardized error response for 2FA failures,
// including the Retry-After header when rate limited.
func RespondSensitive2FAError(c *gin.Context, err error) {
	var se *sensitive2FAError
	if errors.As(err, &se) && se.retryAfter > 0 {
		c.Header("Retry-After", strconv.Itoa(se.retryAfter))
	}
	RespondError(c, statusCodeOf2FAError(err), err.Error())
}

// VerifySensitive2FACore 传输无关的 2FA 校验核心。
// API Key 豁免;未启用 2FA 的用户放行;其余需要有效 code 并强制走速率限制。
func VerifySensitive2FACore(userUUID, code string, isAPIKey bool) error {
	if isAPIKey {
		return nil
	}
	if userUUID == "" {
		return err2FARequired()
	}
	user, err := accounts.GetUserByUUID(userUUID)
	if err != nil {
		return err
	}
	if user.TwoFactor == "" {
		return nil
	}
	if code == "" {
		return err2FARequired()
	}
	res, err := accounts.Verify2FaWithOptions(userUUID, code, accounts.Verify2FAOptions{
		CheckRateLimit: true,
	})
	if err != nil {
		return err
	}
	if res.RateLimited {
		return &sensitive2FAError{
			status:     http.StatusTooManyRequests,
			retryAfter: res.RetryAfterSeconds,
			message:    fmt.Sprintf("Too many failed 2FA attempts. Try again in %d seconds.", res.RetryAfterSeconds),
		}
	}
	if !res.Valid {
		return err2FAInvalid()
	}
	return nil
}

func getSessionToken(c *gin.Context) string {
	if session := c.GetString("session"); session != "" {
		return session
	}
	if session, err := c.Cookie("session_token"); err == nil && session != "" {
		return session
	}
	return ""
}

// VerifySensitive2FA gin 适配层，从 Context 提取参数后委托核心校验（支持当前会话的 Step-Up 宽限窗口）。
func VerifySensitive2FA(c *gin.Context) error {
	_, err := VerifySensitive2FAWithOpts(c, Sensitive2FAOptions{AllowStepUp: true})
	return err
}

// VerifySensitive2FAWithOptions 支持速率限制及可选恢复码校验的敏感操作验证。
func VerifySensitive2FAWithOptions(c *gin.Context, allowRecoveryCode bool) (*accounts.Verify2FAResult, error) {
	return VerifySensitive2FAWithOpts(c, Sensitive2FAOptions{
		AllowRecoveryCode: allowRecoveryCode,
		AllowStepUp:       !allowRecoveryCode,
	})
}

// VerifySensitive2FAWithOpts validates second-factor authorization for sensitive routes.
func VerifySensitive2FAWithOpts(c *gin.Context, opts Sensitive2FAOptions) (*accounts.Verify2FAResult, error) {
	_, isAPIKey := c.Get("api_key")
	if p := GetPrincipal(c); p != nil && p.IsAPIKey {
		isAPIKey = true
	}
	if isAPIKey {
		return &accounts.Verify2FAResult{Valid: true, Method: "api_key"}, nil
	}
	uuidRaw, _ := c.Get("uuid")
	userUUID, _ := uuidRaw.(string)
	if userUUID == "" {
		return nil, err2FARequired()
	}
	user, err := accounts.GetUserByUUID(userUUID)
	if err != nil {
		return nil, err
	}
	if user.TwoFactor == "" {
		return &accounts.Verify2FAResult{Valid: true, Method: "none"}, nil
	}

	code, err := get2FACode(c)
	if err != nil {
		return nil, err
	}
	if code == "" && opts.AllowRecoveryCode {
		if code, err = getRecoveryCode(c); err != nil {
			return nil, err
		}
	}
	if code == "" && opts.AllowStepUp {
		if session := getSessionToken(c); session != "" {
			if _, ok := accounts.GetStepUpExpiry(session, userUUID, c.ClientIP()); ok {
				return &accounts.Verify2FAResult{Valid: true, Method: "step_up"}, nil
			}
		}
	}
	if code == "" {
		return nil, err2FARequired()
	}

	res, err := accounts.Verify2FaWithOptions(userUUID, code, accounts.Verify2FAOptions{
		AllowRecoveryCode: opts.AllowRecoveryCode,
		CheckRateLimit:    true,
		ClientIP:          c.ClientIP(),
	})
	if err != nil {
		return nil, err
	}
	if res.RateLimited {
		return nil, &sensitive2FAError{
			status:     http.StatusTooManyRequests,
			retryAfter: res.RetryAfterSeconds,
			message:    fmt.Sprintf("Too many failed 2FA attempts. Try again in %d seconds.", res.RetryAfterSeconds),
		}
	}
	if !res.Valid {
		return nil, err2FAInvalid()
	}
	if res.Method == "totp" {
		if session := getSessionToken(c); session != "" {
			accounts.GrantStepUp(session, userUUID, c.ClientIP())
		}
	}
	return res, nil
}

const maxSensitiveRequestBytes = 1 << 20

// readSensitiveJSONBody returns the request body as a JSON object for 2FA
// lookups. Binary and multipart uploads carry their factor in a header or the
// query, so they are never consumed here; JSON bodies are capped at 1 MiB.
func readSensitiveJSONBody(c *gin.Context) (map[string]interface{}, error) {
	if c.Request.Body == nil || c.Request.Method == http.MethodGet {
		return nil, nil
	}
	mediaType, _, err := mime.ParseMediaType(c.GetHeader("Content-Type"))
	if err != nil || (mediaType != "application/json" &&
		!(strings.HasPrefix(mediaType, "application/") && strings.HasSuffix(mediaType, "+json"))) {
		return nil, nil
	}
	c.Request.Body = http.MaxBytesReader(c.Writer, c.Request.Body, maxSensitiveRequestBytes)
	bodyBytes, err := io.ReadAll(c.Request.Body)
	if err != nil {
		return nil, err
	}
	c.Request.Body = io.NopCloser(bytes.NewReader(bodyBytes))
	if len(bodyBytes) == 0 {
		return nil, nil
	}
	var body map[string]interface{}
	if err := json.Unmarshal(bodyBytes, &body); err != nil {
		return nil, nil
	}
	return body, nil
}

func getRecoveryCode(c *gin.Context) (string, error) {
	if code, ok := c.Get("recovery_code"); ok {
		if codeString, ok := code.(string); ok && codeString != "" {
			return codeString, nil
		}
	}
	if code := c.GetHeader("X-Recovery-Code"); code != "" {
		return code, nil
	}
	if code := c.Query("recovery_code"); code != "" {
		return code, nil
	}
	body, err := readSensitiveJSONBody(c)
	if err != nil || body == nil {
		return "", err
	}
	if value, ok := body["recovery_code"].(string); ok && value != "" {
		return value, nil
	}
	return "", nil
}

func get2FACode(c *gin.Context) (string, error) {
	if code, ok := c.Get("2fa_code"); ok {
		if codeString, ok := code.(string); ok && codeString != "" {
			return codeString, nil
		}
	}
	if code := c.GetHeader("X-2FA-Code"); code != "" {
		return code, nil
	}
	if code := c.GetHeader("X-Two-Factor-Code"); code != "" {
		return code, nil
	}
	for _, key := range []string{"2fa_code", "two_factor_code", "otp"} {
		if code := c.Query(key); code != "" {
			return code, nil
		}
	}
	body, err := readSensitiveJSONBody(c)
	if err != nil || body == nil {
		return "", err
	}
	for _, key := range []string{"2fa_code", "two_factor_code", "otp"} {
		if value, ok := body[key].(string); ok && value != "" {
			return value, nil
		}
	}
	return "", nil
}

func err2FARequired() error {
	return &sensitive2FAError{status: http.StatusUnauthorized, message: "2FA code is required"}
}

func err2FAInvalid() error {
	return &sensitive2FAError{status: http.StatusUnauthorized, message: "Invalid 2FA code"}
}

func statusCodeOf2FAError(err error) int {
	var tooLarge *http.MaxBytesError
	if errors.As(err, &tooLarge) {
		return http.StatusRequestEntityTooLarge
	}
	var se *sensitive2FAError
	if errors.As(err, &se) && se.status != 0 {
		return se.status
	}
	return http.StatusUnauthorized
}

type sensitive2FAError struct {
	status     int
	retryAfter int
	message    string
}

func (e *sensitive2FAError) Error() string {
	return e.message
}

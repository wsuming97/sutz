package admin

import (
	"bytes"
	"encoding/base64"
	"encoding/json"
	"image/png"
	"io"
	"net/http"
	"strings"
	"sync"
	"time"

	"github.com/gin-gonic/gin"
	"github.com/komari-monitor/komari/database/accounts"
	"github.com/komari-monitor/komari/web/api"
	"github.com/pquerna/otp/totp"
)

const pending2FATTL = 10 * time.Minute

type pending2FAEntry struct {
	secret    string
	expiresAt time.Time
}

var (
	pending2FAMu      sync.Mutex
	pending2FASecrets = make(map[string]pending2FAEntry)
)

// StorePending2FASecret saves a generated 2FA secret server-side bound to a user UUID.
func StorePending2FASecret(uuid, secret string, now time.Time) {
	pending2FAMu.Lock()
	defer pending2FAMu.Unlock()
	for k, v := range pending2FASecrets {
		if now.After(v.expiresAt) {
			delete(pending2FASecrets, k)
		}
	}
	pending2FASecrets[uuid] = pending2FAEntry{
		secret:    secret,
		expiresAt: now.Add(pending2FATTL),
	}
}

// GetPending2FASecret retrieves a valid (non-expired) server-side pending secret for uuid.
func GetPending2FASecret(uuid string, now time.Time) (string, bool) {
	pending2FAMu.Lock()
	defer pending2FAMu.Unlock()
	entry, ok := pending2FASecrets[uuid]
	if !ok {
		return "", false
	}
	if now.After(entry.expiresAt) {
		delete(pending2FASecrets, uuid)
		return "", false
	}
	return entry.secret, true
}

// DeletePending2FASecret removes any pending 2FA secret for uuid.
func DeletePending2FASecret(uuid string) {
	pending2FAMu.Lock()
	delete(pending2FASecrets, uuid)
	pending2FAMu.Unlock()
}

func extractEnable2FACode(c *gin.Context) string {
	if c.Request != nil && c.Request.Body != nil {
		body, err := io.ReadAll(io.LimitReader(c.Request.Body, 16<<10))
		if err == nil && len(body) > 0 {
			var payload struct {
				Code       string `json:"code"`
				TwoFACode  string `json:"2fa_code"`
				OTP        string `json:"otp"`
			}
			if json.Unmarshal(body, &payload) == nil {
				if v := strings.TrimSpace(payload.Code); v != "" {
					return v
				}
				if v := strings.TrimSpace(payload.TwoFACode); v != "" {
					return v
				}
				if v := strings.TrimSpace(payload.OTP); v != "" {
					return v
				}
			}
		}
	}
	for _, key := range []string{"code", "2fa_code", "otp"} {
		if v := strings.TrimSpace(c.Query(key)); v != "" {
			return v
		}
	}
	return ""
}

func wantsRawPNG(c *gin.Context) bool {
	if strings.EqualFold(strings.TrimSpace(c.Query("format")), "png") {
		return true
	}
	accept := strings.ToLower(c.GetHeader("Accept"))
	return strings.Contains(accept, "image/png") && !strings.Contains(accept, "application/json")
}

func Generate2FA(c *gin.Context) {
	uuidVal, exists := c.Get("uuid")
	uuid, ok := uuidVal.(string)
	if !exists || !ok || uuid == "" {
		api.RespondError(c, http.StatusUnauthorized, "Unauthorized")
		return
	}
	secret, img, err := accounts.Generate2Fa()
	if err != nil {
		api.RespondError(c, http.StatusInternalServerError, "Failed to generate 2FA: "+err.Error())
		return
	}
	var pngBuf bytes.Buffer
	if err := png.Encode(&pngBuf, img); err != nil {
		api.RespondError(c, http.StatusInternalServerError, "Failed to encode 2FA QR code: "+err.Error())
		return
	}

	StorePending2FASecret(uuid, secret, time.Now())
	c.Header("Cache-Control", "no-store")

	if wantsRawPNG(c) {
		c.Data(http.StatusOK, "image/png", pngBuf.Bytes())
		return
	}

	api.RespondSuccess(c, gin.H{
		"qr_code": "data:image/png;base64," + base64.StdEncoding.EncodeToString(pngBuf.Bytes()),
		"secret":  secret,
	})
}

func Enable2FA(c *gin.Context) {
	uuidVal, exists := c.Get("uuid")
	uuid, ok := uuidVal.(string)
	if !exists || !ok || uuid == "" {
		api.RespondError(c, http.StatusUnauthorized, "Unauthorized")
		return
	}

	// Prevent silently overwriting an already enabled 2FA secret.
	user, err := accounts.GetUserByUUID(uuid)
	if err != nil {
		api.RespondError(c, http.StatusInternalServerError, "Failed to load user: "+err.Error())
		return
	}
	if user.TwoFactor != "" {
		api.RespondError(c, http.StatusConflict, "2FA is already enabled; disable it before re-enabling")
		return
	}

	code := extractEnable2FACode(c)
	if code == "" {
		api.RespondError(c, http.StatusBadRequest, "2FA code not provided")
		return
	}

	secret, found := GetPending2FASecret(uuid, time.Now())
	if !found || secret == "" {
		api.RespondError(c, http.StatusBadRequest, "2FA setup session expired or not generated; please generate QR code again")
		return
	}

	if !totp.Validate(code, secret) {
		api.RespondError(c, http.StatusBadRequest, "Invalid 2FA code")
		return
	}

	if err := accounts.Enable2Fa(uuid, secret); err != nil {
		api.RespondError(c, http.StatusInternalServerError, "Failed to enable 2FA: "+err.Error())
		return
	}
	DeletePending2FASecret(uuid)

	api.RespondSuccess(c, "2FA enabled successfully")
}

func Disable2FA(c *gin.Context) {
	uuidVal, exists := c.Get("uuid")
	uuid, ok := uuidVal.(string)
	if !exists || !ok || uuid == "" {
		api.RespondError(c, http.StatusUnauthorized, "Unauthorized")
		return
	}
	if err := accounts.Disable2Fa(uuid); err != nil {
		api.RespondError(c, http.StatusInternalServerError, "Failed to disable 2FA: "+err.Error())
		return
	}
	DeletePending2FASecret(uuid)
	api.RespondSuccess(c, "2FA disabled successfully")
}

package public

import (
	"encoding/json"
	"io"
	"net/http"
	"strings"
	"time"

	"github.com/komari-monitor/komari/database/accounts"
	"github.com/komari-monitor/komari/database/auditlog"
	"github.com/komari-monitor/komari/pkg/config"
	"github.com/komari-monitor/komari/utils"
	"github.com/komari-monitor/komari/web/api"

	"github.com/gin-gonic/gin"
)

type LoginRequest struct {
	Username string `json:"username"`
	Password string `json:"password"`
	TwoFa    string `json:"2fa_code"`
}

const (
	sessionCookieMaxAge = 2592000
	maxLoginBodyBytes   = 64 << 10 // 64 KiB
)

var loginLimiter = api.NewAuthRateLimiter(10, 5*time.Minute, 10*time.Minute)

func setSessionCookie(c *gin.Context, value string, maxAge int) {
	http.SetCookie(c.Writer, &http.Cookie{
		Name:     "session_token",
		Value:    value,
		Path:     "/",
		MaxAge:   maxAge,
		Secure:   utils.GetScheme(c) == "https",
		HttpOnly: true,
		SameSite: http.SameSiteLaxMode,
	})
}

func Login(c *gin.Context) {
	DisablePasswordLogin, _ := config.GetAs[bool](config.DisablePasswordLoginKey, false)
	if DisablePasswordLogin {
		api.RespondError(c, http.StatusForbidden, "Password login is disabled")
		return
	}

	now := time.Now()
	clientIP := c.ClientIP()
	ipKey := "ip:" + clientIP
	if !loginLimiter.Allow(ipKey, now) {
		api.RespondError(c, http.StatusTooManyRequests, "Too many failed login attempts, please try again later")
		return
	}

	bodyBytes, err := io.ReadAll(io.LimitReader(c.Request.Body, maxLoginBodyBytes+1))
	if err != nil {
		api.RespondError(c, http.StatusBadRequest, "Invalid request body: "+err.Error())
		return
	}
	if len(bodyBytes) > maxLoginBodyBytes {
		api.RespondError(c, http.StatusRequestEntityTooLarge, "Request body too large")
		return
	}
	var data LoginRequest
	err = json.Unmarshal(bodyBytes, &data)
	if err != nil {
		api.RespondError(c, http.StatusBadRequest, "Invalid request body: "+err.Error())
		return
	}
	if data.Username == "" || data.Password == "" {
		api.RespondError(c, http.StatusBadRequest, "Invalid request body: Username and password are required")
		return
	}

	acctKey := "acct:" + clientIP + ":" + strings.ToLower(strings.TrimSpace(data.Username))
	if !loginLimiter.Allow(acctKey, now) {
		api.RespondError(c, http.StatusTooManyRequests, "Too many failed login attempts, please try again later")
		return
	}

	uuid, success := accounts.CheckPassword(data.Username, data.Password)
	if !success {
		loginLimiter.RecordFailure(ipKey, now)
		loginLimiter.RecordFailure(acctKey, now)
		api.RespondError(c, http.StatusUnauthorized, "Invalid credentials")
		return
	}
	// 2FA
	user, _ := accounts.GetUserByUUID(uuid)
	if user.TwoFactor != "" { // 开启了2FA
		if data.TwoFa == "" {
			api.RespondError(c, http.StatusUnauthorized, "2FA code is required")
			return
		}
		if ok, err := accounts.Verify2Fa(uuid, data.TwoFa); err != nil || !ok {
			loginLimiter.RecordFailure(ipKey, now)
			loginLimiter.RecordFailure(acctKey, now)
			api.RespondError(c, http.StatusUnauthorized, "Invalid 2FA code")
			return
		}
	}
	loginLimiter.Reset(acctKey)

	// Create session
	session, err := accounts.CreateSession(uuid, sessionCookieMaxAge, c.Request.UserAgent(), clientIP, "password")
	if err != nil {
		api.RespondError(c, http.StatusInternalServerError, "Failed to create session: "+err.Error())
		return
	}
	setSessionCookie(c, session, sessionCookieMaxAge)
	auditlog.Log(clientIP, uuid, "logged in (password)", "login")
	// Do not expose raw HttpOnly session_token in the JSON body.
	api.RespondSuccess(c, gin.H{"logged_in": true})
}

func Logout(c *gin.Context) {
	// Block cross-site GET logout CSRF while preserving same-origin navigation compatibility.
	if c.Request.Method == http.MethodGet {
		fetchSite := strings.ToLower(strings.TrimSpace(c.GetHeader("Sec-Fetch-Site")))
		if fetchSite == "cross-site" {
			api.RespondError(c, http.StatusForbidden, "Cross-site logout rejected")
			return
		}
	}
	session, _ := c.Cookie("session_token")
	if session != "" {
		_ = accounts.DeleteSession(session)
	}
	setSessionCookie(c, "", -1)
	auditlog.Log(c.ClientIP(), "", "logged out", "logout")
	if c.Request.Method == http.MethodPost {
		api.RespondSuccess(c, gin.H{"logged_out": true})
		return
	}
	c.Redirect(http.StatusFound, "/")
}

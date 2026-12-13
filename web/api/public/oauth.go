package public

import (
	"fmt"
	"net/http"

	"github.com/gin-gonic/gin"
	"github.com/komari-monitor/komari/database/accounts"
	"github.com/komari-monitor/komari/database/auditlog"
	"github.com/komari-monitor/komari/pkg/config"
	"github.com/komari-monitor/komari/utils"
	"github.com/komari-monitor/komari/web/oauth"
)

func setOAuthCookie(c *gin.Context, name, value string, maxAge int) {
	http.SetCookie(c.Writer, &http.Cookie{
		Name:     name,
		Value:    value,
		Path:     "/",
		MaxAge:   maxAge,
		Secure:   utils.GetScheme(c) == "https",
		HttpOnly: true,
		SameSite: http.SameSiteLaxMode,
	})
}

// /api/oauth
func OAuth(c *gin.Context) {
	OAuthEnabled, _ := config.GetAs[bool](config.OAuthEnabledKey, false)
	if !OAuthEnabled {
		c.JSON(http.StatusForbidden, gin.H{"status": "error", "error": "OAuth is not enabled"})
		return
	}
	provider := oauth.CurrentProvider()
	if provider == nil {
		c.JSON(http.StatusServiceUnavailable, gin.H{"status": "error", "error": "OAuth provider is not configured"})
		return
	}

	authURL, state := provider.GetAuthorizationURL(utils.GetCallbackURL(c))
	if authURL == "" || state == "" {
		c.JSON(http.StatusInternalServerError, gin.H{"status": "error", "error": "Failed to generate OAuth authorization URL"})
		return
	}

	setOAuthCookie(c, "oauth_state", state, 600)
	c.Redirect(http.StatusFound, authURL)
}

// /api/oauth_callback
func OAuthCallback(c *gin.Context) {
	OAuthEnabled, _ := config.GetAs[bool](config.OAuthEnabledKey, false)
	if !OAuthEnabled {
		c.JSON(http.StatusForbidden, gin.H{"status": "error", "error": "OAuth is not enabled"})
		return
	}
	provider := oauth.CurrentProvider()
	if provider == nil {
		c.JSON(http.StatusServiceUnavailable, gin.H{"status": "error", "error": "OAuth provider is not configured"})
		return
	}

	// 严格验证 state 防止 CSRF 攻击（包括 QQ 在内的所有提供商）
	state, _ := c.Cookie("oauth_state")
	setOAuthCookie(c, "oauth_state", "", -1)
	if state == "" || state != c.Query("state") {
		c.JSON(http.StatusBadRequest, gin.H{"status": "error", "error": "Invalid state"})
		return
	}

	queries := make(map[string]string)
	for key, values := range c.Request.URL.Query() {
		if len(values) > 0 {
			queries[key] = values[0]
		}
	}
	oidcUser, err := provider.OnCallback(c, state, queries, utils.GetCallbackURL(c))
	if err != nil {
		auditlog.EventLog("error", "OAuth callback failed: "+err.Error())
		c.JSON(http.StatusInternalServerError, gin.H{"status": "error", "error": "Failed to authenticate with OAuth provider"})
		return
	}
	if oidcUser.UserId == "" {
		c.JSON(http.StatusBadRequest, gin.H{"status": "error", "error": "OAuth provider returned empty user ID"})
		return
	}

	// ID作为SSO ID
	ssoID := fmt.Sprintf("%s_%s", provider.GetName(), oidcUser.UserId)

	// 如果cookie中有binding_external_account，说明是绑定外部账号
	uuid, _ := c.Cookie("binding_external_account")
	setOAuthCookie(c, "binding_external_account", "", -1)
	if uuid != "" {
		session, _ := c.Cookie("session_token")
		user, err := accounts.GetUserBySession(session)
		if err != nil || user.UUID != uuid {
			c.JSON(http.StatusUnauthorized, gin.H{"status": "error", "message": "Binding failed"})
			return
		}
		if err := accounts.BindingExternalAccount(user.UUID, ssoID); err != nil {
			c.JSON(http.StatusInternalServerError, gin.H{"status": "error", "message": "Binding failed"})
			return
		}
		auditlog.Log(c.ClientIP(), user.UUID, "bound external account (OAuth), sso_id: "+ssoID, "login")
		c.Redirect(http.StatusFound, "/admin")
		return
	}

	// 尝试获取用户
	user, err := accounts.GetUserBySSO(ssoID)
	if err != nil {
		c.JSON(http.StatusUnauthorized, gin.H{
			"status":  "error",
			"message": "please log in and bind your external account first.",
		})
		return
	}

	// 若账号已启用 2FA，禁止 OAuth 直接绕过 2FA 签发会话
	if user.TwoFactor != "" {
		c.JSON(http.StatusUnauthorized, gin.H{
			"status":  "error",
			"message": "2FA is enabled on this account; OAuth login cannot bypass 2FA verification",
		})
		return
	}

	// 创建会话
	session, err := accounts.CreateSession(user.UUID, sessionCookieMaxAge, c.Request.UserAgent(), c.ClientIP(), "oauth")
	if err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"status": "error", "message": err.Error()})
		return
	}

	setSessionCookie(c, session, sessionCookieMaxAge)
	auditlog.Log(c.ClientIP(), user.UUID, "logged in (OAuth)", "login")
	c.Redirect(http.StatusFound, "/admin")
}

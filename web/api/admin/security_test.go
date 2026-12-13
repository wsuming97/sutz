package admin

import (
	"bytes"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/gin-gonic/gin"
)

func TestSafeThemeDir_BlocksPathTraversal(t *testing.T) {
	base := t.TempDir()

	badShorts := []string{"..", "../..", "a/b", `a\b`, "default", "", ".", "..\\data", "foo..bar"}
	for _, s := range badShorts {
		if _, err := SafeThemeDir(base, s); err == nil {
			t.Fatalf("expected SafeThemeDir(%q) to fail", s)
		}
	}

	okDir, err := SafeThemeDir(base, "my-theme_2026")
	if err != nil || okDir == "" {
		t.Fatalf("expected valid theme short to succeed, got dir=%q err=%v", okDir, err)
	}
}

func TestPending2FASecretStore_ServerSideAndExpiry(t *testing.T) {
	now := time.Date(2026, 12, 10, 12, 0, 0, 0, time.UTC)
	StorePending2FASecret("user-a", "JBSWY3DPEHPK3PXP", now)
	defer DeletePending2FASecret("user-a")

	if got, ok := GetPending2FASecret("user-a", now.Add(5*time.Minute)); !ok || got != "JBSWY3DPEHPK3PXP" {
		t.Fatalf("expected valid pending secret, got %q ok=%v", got, ok)
	}
	if _, ok := GetPending2FASecret("user-b", now.Add(1*time.Minute)); ok {
		t.Fatalf("expected pending secret to be isolated per user UUID")
	}
	if _, ok := GetPending2FASecret("user-a", now.Add(pending2FATTL+time.Second)); ok {
		t.Fatalf("expected expired pending secret to be rejected")
	}
}

func TestExtractEnable2FACode_JSONAndQuery(t *testing.T) {
	gin.SetMode(gin.TestMode)

	// Shared contract with frontend: POST /api/admin/2fa/enable with {"code": "123456"}
	w := httptest.NewRecorder()
	c, _ := gin.CreateTestContext(w)
	c.Request = httptest.NewRequest("POST", "/api/admin/2fa/enable", bytes.NewBufferString(`{"code":"123456"}`))
	c.Request.Header.Set("Content-Type", "application/json")
	if got := extractEnable2FACode(c); got != "123456" {
		t.Fatalf("expected JSON code 123456, got %q", got)
	}

	// Backward-compatible query fallback
	w2 := httptest.NewRecorder()
	c2, _ := gin.CreateTestContext(w2)
	c2.Request = httptest.NewRequest("POST", "/api/admin/2fa/enable?code=654321", nil)
	if got := extractEnable2FACode(c2); got != "654321" {
		t.Fatalf("expected query code 654321, got %q", got)
	}
}

func TestGenerate2FA_JSONAndPNGCompatibility(t *testing.T) {
	gin.SetMode(gin.TestMode)
	defer DeletePending2FASecret("user-gen-1")

	// 1. Default JSON response matching frontend account.tsx contract
	w := httptest.NewRecorder()
	c, _ := gin.CreateTestContext(w)
	c.Request = httptest.NewRequest(http.MethodGet, "/api/admin/2fa/generate", nil)
	c.Set("uuid", "user-gen-1")
	Generate2FA(c)

	if w.Code != http.StatusOK {
		t.Fatalf("expected 200 OK, got %d body=%s", w.Code, w.Body.String())
	}
	if w.Header().Get("Cache-Control") != "no-store" {
		t.Fatalf("expected Cache-Control: no-store, got %q", w.Header().Get("Cache-Control"))
	}
	if strings.Contains(w.Header().Get("Set-Cookie"), "2fa_secret") {
		t.Fatalf("must NOT set client-side 2fa_secret cookie")
	}

	var resp struct {
		Status string `json:"status"`
		Data   struct {
			QRCode string `json:"qr_code"`
			Secret string `json:"secret"`
		} `json:"data"`
	}
	if err := json.Unmarshal(w.Body.Bytes(), &resp); err != nil {
		t.Fatalf("expected valid JSON response, err=%v body=%s", err, w.Body.String())
	}
	if resp.Status != "success" || resp.Data.Secret == "" || !strings.HasPrefix(resp.Data.QRCode, "data:image/png;base64,") {
		t.Fatalf("unexpected Generate2FA JSON response: %+v", resp)
	}
	stored, ok := GetPending2FASecret("user-gen-1", time.Now())
	if !ok || stored != resp.Data.Secret {
		t.Fatalf("expected server-side pending secret %q, got %q (ok=%v)", resp.Data.Secret, stored, ok)
	}

	// 2. Explicit ?format=png raw PNG compatibility branch
	wPNG := httptest.NewRecorder()
	cPNG, _ := gin.CreateTestContext(wPNG)
	cPNG.Request = httptest.NewRequest(http.MethodGet, "/api/admin/2fa/generate?format=png", nil)
	cPNG.Set("uuid", "user-gen-1")
	Generate2FA(cPNG)

	if wPNG.Code != http.StatusOK || !strings.HasPrefix(wPNG.Header().Get("Content-Type"), "image/png") {
		t.Fatalf("expected 200 image/png for ?format=png, got code=%d ct=%q", wPNG.Code, wPNG.Header().Get("Content-Type"))
	}
	if !bytes.HasPrefix(wPNG.Body.Bytes(), []byte{0x89, 'P', 'N', 'G'}) {
		t.Fatalf("expected PNG magic header in raw response")
	}
}

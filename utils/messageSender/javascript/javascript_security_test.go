package javascript

import (
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func TestJavaScriptSender_BlocksRequire(t *testing.T) {
	tmp := t.TempDir()
	secretJSON := filepath.Join(tmp, "secret.json")
	if err := os.WriteFile(secretJSON, []byte(`{"api_key":"TOP_SECRET"}`), 0600); err != nil {
		t.Fatal(err)
	}

	sender := &JavaScriptSender{ExecTimeout: 2 * time.Second}
	sender.Script = fmt.Sprintf(`
		function sendMessage(msg, title) {
			var s = require(%q);
			return s.api_key === "TOP_SECRET";
		}
	`, filepath.ToSlash(secretJSON))

	if err := sender.Init(); err != nil {
		t.Fatalf("Init should succeed for syntactically valid function: %v", err)
	}
	err := sender.SendTextMessage("hello", "test")
	if err == nil || !strings.Contains(err.Error(), "require") {
		t.Fatalf("expected ReferenceError blocking require(), got err=%v", err)
	}
}

func TestJavaScriptSender_BlocksLoopbackSSRF(t *testing.T) {
	hit := false
	ts := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		hit = true
		_, _ = w.Write([]byte("INTERNAL_SECRET"))
	}))
	defer ts.Close()

	sender := &JavaScriptSender{ExecTimeout: 3 * time.Second}
	sender.Script = fmt.Sprintf(`
		async function sendMessage(msg, title) {
			await fetch(%q);
			return true;
		}
	`, ts.URL)

	if err := sender.Init(); err != nil {
		t.Fatalf("Init failed: %v", err)
	}
	err := sender.SendTextMessage("hello", "test")
	if err == nil {
		t.Fatalf("expected loopback SSRF fetch to be blocked")
	}
	if hit {
		t.Fatalf("internal loopback server should never have been contacted")
	}
}

func TestJavaScriptSender_InterruptsInfiniteLoopOnTimeout(t *testing.T) {
	sender := &JavaScriptSender{ExecTimeout: 150 * time.Millisecond}
	sender.Script = `
		function sendMessage(msg, title) {
			while (true) {}
		}
	`
	if err := sender.Init(); err != nil {
		t.Fatalf("Init failed: %v", err)
	}
	start := time.Now()
	err := sender.SendTextMessage("hi", "test")
	elapsed := time.Since(start)
	if err == nil || !strings.Contains(strings.ToLower(err.Error()), "timeout") {
		t.Fatalf("expected timeout error, got: %v", err)
	}
	if elapsed > 2*time.Second {
		t.Fatalf("timeout took too long: %v", elapsed)
	}
}

func TestJavaScriptSender_ValidScriptSucceeds(t *testing.T) {
	sender := &JavaScriptSender{ExecTimeout: 2 * time.Second}
	sender.Script = `
		function sendMessage(msg, title) {
			return msg === "ok" && title === "t";
		}
	`
	if err := sender.Init(); err != nil {
		t.Fatalf("Init failed: %v", err)
	}
	if err := sender.SendTextMessage("ok", "t"); err != nil {
		t.Fatalf("expected valid script to succeed, got: %v", err)
	}
}

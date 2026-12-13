package api

import (
	"encoding/json"
	"net/http"
	"strings"
	"sync"
	"time"

	"github.com/gin-gonic/gin"
	"github.com/gorilla/websocket"
	"github.com/komari-monitor/komari/database/accounts"
	"github.com/komari-monitor/komari/database/dbcore"
	"github.com/komari-monitor/komari/database/models"
	v1 "github.com/komari-monitor/komari/protocol/v1"
	agent_runtime "github.com/komari-monitor/komari/web/agent"
)

const (
	wsClientsReadLimit  = 64 << 10 // 64 KiB
	wsClientsWriteWait  = 10 * time.Second
	wsSnapshotCacheTTL  = 1 * time.Second
)

type wsClientsSnapshotPayload struct {
	Online []string             `json:"online"`
	Data   map[string]v1.Report `json:"data"`
}

type cachedWSSnapshot struct {
	mu      sync.Mutex
	payload []byte
	builtAt time.Time
}

var (
	wsAdminSnapshotCache cachedWSSnapshot
	wsGuestSnapshotCache cachedWSSnapshot
)

// buildClientsPayload constructs a value-copied snapshot without mutating shared *v1.Report pointers.
func buildClientsPayload(isLogin bool, hiddenMap map[string]bool, filterUUID string) wsClientsSnapshotPayload {
	resp := wsClientsSnapshotPayload{
		Online: []string{},
		Data:   map[string]v1.Report{},
	}

	for _, key := range agent_runtime.GetAllOnlineUUIDs() {
		if !isLogin && hiddenMap[key] {
			continue
		}
		if filterUUID != "" && key != filterUUID {
			continue
		}
		resp.Online = append(resp.Online, key)
	}

	for key, reportPtr := range agent_runtime.GetLatestReport() {
		if reportPtr == nil {
			continue
		}
		if !isLogin && hiddenMap[key] {
			continue
		}
		if filterUUID != "" && key != filterUUID {
			continue
		}
		// Copy by value before mutating fields to prevent data race on shared *v1.Report.
		rep := *reportPtr
		rep.UUID = ""
		if rep.CPU.Usage == 0 {
			rep.CPU.Usage = 0.01
		}
		resp.Data[key] = rep
	}

	return resp
}

func getOrBuildAllClientsSnapshot(isLogin bool, hiddenMap map[string]bool) ([]byte, error) {
	cache := &wsGuestSnapshotCache
	if isLogin {
		cache = &wsAdminSnapshotCache
	}
	now := time.Now()
	cache.mu.Lock()
	if len(cache.payload) > 0 && now.Sub(cache.builtAt) < wsSnapshotCacheTTL {
		out := cache.payload
		cache.mu.Unlock()
		return out, nil
	}
	cache.mu.Unlock()

	payload := buildClientsPayload(isLogin, hiddenMap, "")
	encoded, err := json.Marshal(gin.H{"status": "success", "data": payload})
	if err != nil {
		return nil, err
	}

	cache.mu.Lock()
	cache.payload = encoded
	cache.builtAt = now
	cache.mu.Unlock()
	return encoded, nil
}

func loadHiddenClientMap() map[string]bool {
	hiddenMap := map[string]bool{}
	var hiddenClients []models.Client
	db := dbcore.GetDBInstance()
	_ = db.Select("uuid").Where("hidden = ?", true).Find(&hiddenClients).Error
	for _, cli := range hiddenClients {
		hiddenMap[cli.UUID] = true
	}
	return hiddenMap
}

func GetClients(c *gin.Context) {
	if !IsWebSocketUpgrade(c) {
		c.JSON(http.StatusBadRequest, gin.H{"status": "error", "error": "Require WebSocket upgrade"})
		return
	}
	conn, err := UpgradeWebSocket(c)
	if err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"status": "error", "error": "Failed to upgrade to WebSocket." + err.Error()})
		return
	}
	conn.SetReadLimit(wsClientsReadLimit)
	defer conn.Close()

	isLogin := false
	session, _ := c.Cookie("session_token")
	if session != "" {
		if _, err := accounts.GetUserBySession(session); err == nil {
			isLogin = true
		}
	}

	for {
		_, data, err := conn.ReadMessage()
		if err != nil {
			return
		}
		message := string(data)

		uuID := ""
		if message != "get" {
			if strings.HasPrefix(message, "get ") {
				uuID = strings.TrimSpace(strings.TrimPrefix(message, "get "))
			} else {
				_ = conn.SetWriteDeadline(time.Now().Add(wsClientsWriteWait))
				_ = conn.WriteJSON(gin.H{"status": "error", "error": "Invalid message"})
				continue
			}
		}

		// Periodically re-check session validity on long-lived WS connections.
		if isLogin && session != "" {
			if _, err := accounts.GetUserBySession(session); err != nil {
				isLogin = false
			}
		}

		var hiddenMap map[string]bool
		if !isLogin {
			hiddenMap = loadHiddenClientMap()
		}

		_ = conn.SetWriteDeadline(time.Now().Add(wsClientsWriteWait))
		if uuID == "" {
			encoded, err := getOrBuildAllClientsSnapshot(isLogin, hiddenMap)
			if err != nil {
				return
			}
			if err := conn.WriteMessage(websocket.TextMessage, encoded); err != nil {
				return
			}
			continue
		}

		resp := buildClientsPayload(isLogin, hiddenMap, uuID)
		if err := conn.WriteJSON(gin.H{"status": "success", "data": resp}); err != nil {
			return
		}
	}
}

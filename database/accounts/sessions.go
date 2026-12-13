package accounts

import (
	"errors"
	"fmt"
	"net"
	"sync"
	"time"

	"github.com/komari-monitor/komari/database/dbcore"
	"github.com/komari-monitor/komari/database/models"
	messageevent "github.com/komari-monitor/komari/database/models/messageEvent"
	"github.com/komari-monitor/komari/pkg/config"
	"github.com/komari-monitor/komari/utils"
	"github.com/komari-monitor/komari/utils/geoip"
	"github.com/komari-monitor/komari/utils/messageSender"
)

// GetAllSessions 获取所有会话
func GetAllSessions() (sessions []models.Session, err error) {
	db := dbcore.GetDBInstance()
	err = db.Find(&sessions).Error
	if err != nil {
		return nil, err
	}
	return sessions, nil
}

// CreateSession 创建新会话
func CreateSession(uuid string, expires int, userAgent, ip, login_method string) (string, error) {
	db := dbcore.GetDBInstance()
	session := utils.GenerateRandomString(32)

	sessionRecord := models.Session{
		UUID:         uuid,
		Session:      session,
		Expires:      models.FromTime(time.Now().Add(time.Duration(expires) * time.Second)),
		UserAgent:    userAgent,
		Ip:           ip,
		LoginMethod:  login_method,
		LatestOnline: models.FromTime(time.Now()),
	}
	go func() {
		LoginNotification, _ := config.GetAs[bool](config.LoginNotificationKey, false)
		if LoginNotification {
			ipAddr := net.ParseIP(ip)
			ipinfo, _ := geoip.GetGeoInfo(ipAddr)
			loc := "unknown"
			if ipinfo != nil && ipinfo.Name != "" {
				loc = ipinfo.Name
			}
			messageSender.SendEvent(models.EventMessage{
				Event:   messageevent.Login,
				Time:    time.Now(),
				Message: fmt.Sprintf("%s: %s (%s)\n%s", login_method, ip, loc, userAgent),
				Emoji:   "🔑",
			})
		}
	}()

	err := db.Create(&sessionRecord).Error
	if err != nil {
		return "", err
	}
	return session, nil
}

// GetSession 根据会话 ID 获取 UUID
func GetSession(session string) (uuid string, err error) {
	db := dbcore.GetDBInstance()
	var sessionRecord models.Session
	err = db.Where("session = ?", session).First(&sessionRecord).Error
	if err != nil {
		return "", err
	}

	if time.Now().After(sessionRecord.Expires.ToTime()) {
		// 会话已过期，删除它
		_ = DeleteSession(session)
		return "", errors.New("session expired")
	}

	return sessionRecord.UUID, nil
}

type sessionTouch struct {
	at time.Time
	ua string
	ip string
}

var (
	sessionTouchMu   sync.Mutex
	sessionTouchMap  = make(map[string]sessionTouch)
	sessionTouchTTL  = 60 * time.Second
)

func shouldTouchSession(session, userAgent, ip string, now time.Time) bool {
	sessionTouchMu.Lock()
	defer sessionTouchMu.Unlock()

	// Periodically prune stale entries to keep memory bounded.
	if len(sessionTouchMap) > 256 {
		cutoff := now.Add(-5 * time.Minute)
		for k, v := range sessionTouchMap {
			if v.at.Before(cutoff) {
				delete(sessionTouchMap, k)
			}
		}
	}

	if prev, ok := sessionTouchMap[session]; ok {
		if now.Sub(prev.at) < sessionTouchTTL && prev.ua == userAgent && prev.ip == ip {
			return false
		}
	}
	sessionTouchMap[session] = sessionTouch{at: now, ua: userAgent, ip: ip}
	return true
}

func clearSessionTouch(session string) {
	sessionTouchMu.Lock()
	delete(sessionTouchMap, session)
	sessionTouchMu.Unlock()
}

func clearAllSessionTouches() {
	sessionTouchMu.Lock()
	clear(sessionTouchMap)
	sessionTouchMu.Unlock()
}

func GetUserBySession(session string) (models.User, error) {
	if session == "" {
		return models.User{}, errors.New("empty session")
	}
	db := dbcore.GetDBInstance()
	var sessionRecord models.Session
	err := db.Where("session = ?", session).First(&sessionRecord).Error
	if err != nil {
		return models.User{}, err
	}
	if time.Now().After(sessionRecord.Expires.ToTime()) {
		_ = DeleteSession(session)
		return models.User{}, errors.New("session expired")
	}
	return GetUserByUUID(sessionRecord.UUID)
}

// DeleteSession 删除指定会话
func DeleteSession(session string) (err error) {
	clearSessionTouch(session)
	db := dbcore.GetDBInstance()
	result := db.Where("session = ?", session).Delete(&models.Session{})
	if result.Error != nil {
		return result.Error
	}
	return nil
}

func DeleteAllSessions() error {
	clearAllSessionTouches()
	db := dbcore.GetDBInstance()
	result := db.Where("1 = 1").Delete(&models.Session{})
	if result.Error != nil {
		return result.Error
	}
	return nil
}

func UpdateLatestOnline(session string) error {
	db := dbcore.GetDBInstance()
	return db.Model(&models.Session{}).Where("session = ?", session).Update("latest_online", models.FromTime(time.Now())).Error
}

func UpdateLatestUserAgent(session, userAgent string) error {
	db := dbcore.GetDBInstance()
	return db.Model(&models.Session{}).Where("session = ?", session).Update("latest_user_agent", userAgent).Error
}
func UpdateLatestIp(session, ip string) error {
	db := dbcore.GetDBInstance()
	return db.Model(&models.Session{}).Where("session = ?", session).Update("latest_ip", ip).Error
}

func UpdateLatest(session, useragent, ip string) error {
	now := time.Now()
	if !shouldTouchSession(session, useragent, ip, now) {
		return nil
	}
	db := dbcore.GetDBInstance()
	return db.Model(&models.Session{}).Where("session = ?", session).Updates(map[string]interface{}{
		"latest_online":     models.FromTime(now),
		"latest_user_agent": useragent,
		"latest_ip":         ip,
	}).Error
}

func RemoveExpiredSessions() error {
	db := dbcore.GetDBInstance()
	result := db.Where("expires < ?", models.FromTime(time.Now())).Delete(&models.Session{})
	if result.Error != nil {
		return result.Error
	}
	return nil
}

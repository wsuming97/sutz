package geoip // 与 geoip.go 保持相同的包名，表示它们是同一个包的组成部分

import (
	"fmt"
	"io"
	"log"
	"net"
	"net/http"
	"os"
	"path/filepath"
	"sync"
	"time"

	"github.com/komari-monitor/komari/database/auditlog"
	"github.com/oschwald/maxminddb-golang"
)

// GeoIpUrl 是 MaxMind 数据库的下载地址。
var GeoIpUrl = "https://raw.githubusercontent.com/Loyalsoldier/geoip/release/GeoLite2-Country.mmdb"

// GeoIpFilePath 是本地存储 MaxMind 数据库的路径。
var GeoIpFilePath = "./data/GeoLite2-Country.mmdb"

const maxMMDBDownloadBytes = 100 << 20 // 100 MiB

var mmdbHTTPClient = &http.Client{Timeout: 60 * time.Second}

// GeoIpRecord 结构体定义了 MaxMind 数据库查询结果的原始结构。
type GeoIpRecord struct {
	Country struct {
		ISOCode string            `maxminddb:"iso_code"`
		Names   map[string]string `maxminddb:"names"`
	} `maxminddb:"country"`
}

// MaxMindGeoIPService 是 GeoIPService 接口的一个具体实现，
// 它使用 MaxMind 数据库作为后端。
type MaxMindGeoIPService struct {
	maxMindDBReader *maxminddb.Reader
	dbFilePath      string
	mu              sync.RWMutex
}

// Name 返回服务的名称。
func (s *MaxMindGeoIPService) Name() string {
	return "MaxMind"
}

// NewMaxMindGeoIPService 创建并返回一个 MaxMindGeoIPService 实例。
func NewMaxMindGeoIPService() (*MaxMindGeoIPService, error) {
	return NewMaxMindGeoIPServiceAt(GeoIpFilePath)
}

// NewMaxMindGeoIPServiceAt creates a MaxMindGeoIPService backed by a custom path (useful for tests).
func NewMaxMindGeoIPServiceAt(dbFilePath string) (*MaxMindGeoIPService, error) {
	service := &MaxMindGeoIPService{
		dbFilePath: dbFilePath,
	}

	if err := os.MkdirAll(filepath.Dir(dbFilePath), 0755); err != nil {
		auditlog.Log("", "", "Failed to create data directory for MaxMind database: "+err.Error(), "error")
		return nil, fmt.Errorf("failed to create data directory for MaxMind database: %w", err)
	}

	if _, err := os.Stat(dbFilePath); os.IsNotExist(err) {
		if err := service.UpdateDatabase(); err != nil {
			auditlog.Log("", "", "Failed to download initial MaxMind database: "+err.Error(), "error")
			return nil, fmt.Errorf("failed to download initial MaxMind database: %w", err)
		}
		return service, nil
	}

	if err := service.initialize(); err != nil {
		auditlog.Log("", "", "Failed to initialize MaxMind database: "+err.Error(), "error")
		return nil, fmt.Errorf("failed to initialize MaxMind database: %w", err)
	}
	return service, nil
}

// initialize 初始化或重新加载 MaxMind 数据库。
func (s *MaxMindGeoIPService) initialize() error {
	s.mu.Lock()
	defer s.mu.Unlock()

	if s.maxMindDBReader != nil {
		_ = s.maxMindDBReader.Close()
		s.maxMindDBReader = nil
	}

	reader, err := maxminddb.Open(s.dbFilePath)
	if err != nil {
		return fmt.Errorf("error opening MaxMind database at %s: %w", s.dbFilePath, err)
	}
	s.maxMindDBReader = reader
	return nil
}

// GetGeoInfo 根据 IP 地址获取 MaxMind 的地理位置信息。
func (s *MaxMindGeoIPService) GetGeoInfo(ip net.IP) (*GeoInfo, error) {
	s.mu.RLock()
	defer s.mu.RUnlock()

	if s.maxMindDBReader == nil {
		return nil, fmt.Errorf("MaxMind database is not initialized or failed to open")
	}
	if ip == nil {
		return nil, fmt.Errorf("IP address cannot be nil")
	}

	var record GeoIpRecord
	if err := s.maxMindDBReader.Lookup(ip, &record); err != nil {
		return nil, fmt.Errorf("error looking up IP %s in MaxMind database: %w", ip.String(), err)
	}

	geoInfo := &GeoInfo{
		ISOCode: record.Country.ISOCode,
		Name:    record.Country.Names["en"],
	}
	if geoInfo.Name == "" && geoInfo.ISOCode != "" {
		geoInfo.Name = geoInfo.ISOCode
	}
	return geoInfo, nil
}

// UpdateDatabase downloads the latest GeoLite2-Country.mmdb into a sibling temp
// file (without holding s.mu during network I/O), verifies it opens cleanly,
// then swaps the reader and atomically renames the file under s.mu.Lock() with
// defer s.mu.Unlock() so error branches can never deadlock or corrupt mmap.
func (s *MaxMindGeoIPService) UpdateDatabase() error {
	resp, err := mmdbHTTPClient.Get(GeoIpUrl)
	if err != nil {
		return fmt.Errorf("failed to initiate MaxMind database download: %w", err)
	}
	defer resp.Body.Close()

	if resp.StatusCode != http.StatusOK {
		return fmt.Errorf("failed to download MaxMind database: HTTP status %s", resp.Status)
	}

	dir := filepath.Dir(s.dbFilePath)
	if err := os.MkdirAll(dir, 0755); err != nil {
		return fmt.Errorf("failed to create data directory for MaxMind database update: %w", err)
	}

	tmpFile, err := os.CreateTemp(dir, ".GeoLite2-Country-*.mmdb.tmp")
	if err != nil {
		return fmt.Errorf("failed to create temp MaxMind database file: %w", err)
	}
	tmpPath := tmpFile.Name()
	cleanupTmp := true
	defer func() {
		if cleanupTmp {
			_ = os.Remove(tmpPath)
		}
	}()

	written, err := io.Copy(tmpFile, io.LimitReader(resp.Body, maxMMDBDownloadBytes+1))
	if err != nil {
		_ = tmpFile.Close()
		return fmt.Errorf("failed to write MaxMind database file: %w", err)
	}
	if written > maxMMDBDownloadBytes {
		_ = tmpFile.Close()
		return fmt.Errorf("downloaded MaxMind database exceeds %d byte limit", maxMMDBDownloadBytes)
	}
	if err := tmpFile.Sync(); err != nil {
		_ = tmpFile.Close()
		return fmt.Errorf("failed to sync MaxMind database temp file: %w", err)
	}
	if err := tmpFile.Close(); err != nil {
		return fmt.Errorf("failed to close MaxMind database temp file: %w", err)
	}

	// Pre-validate downloaded file before touching the active reader/file.
	probeReader, err := maxminddb.Open(tmpPath)
	if err != nil {
		return fmt.Errorf("downloaded MaxMind database is invalid: %w", err)
	}
	_ = probeReader.Close()

	// Swap under exclusive lock with guaranteed defer Unlock.
	s.mu.Lock()
	defer s.mu.Unlock()

	if s.maxMindDBReader != nil {
		_ = s.maxMindDBReader.Close()
		s.maxMindDBReader = nil
	}
	if err := os.Rename(tmpPath, s.dbFilePath); err != nil {
		// Reopen old file if rename failed so service stays usable.
		if oldReader, openErr := maxminddb.Open(s.dbFilePath); openErr == nil {
			s.maxMindDBReader = oldReader
		}
		return fmt.Errorf("failed to replace MaxMind database file: %w", err)
	}
	cleanupTmp = false

	newReader, err := maxminddb.Open(s.dbFilePath)
	if err != nil {
		return fmt.Errorf("error opening updated MaxMind database at %s: %w", s.dbFilePath, err)
	}
	s.maxMindDBReader = newReader
	return nil
}

// Close 实现了 GeoIPService 接口的 Close 方法。
func (s *MaxMindGeoIPService) Close() error {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.maxMindDBReader != nil {
		err := s.maxMindDBReader.Close()
		s.maxMindDBReader = nil
		if err != nil {
			return fmt.Errorf("error closing MaxMind database: %w", err)
		}
	}
	log.Println("MaxMind GeoIP service closed.")
	return nil
}

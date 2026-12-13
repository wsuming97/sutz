package clients

import (
	"encoding/json"
	"fmt"
	"log"
	"math"
	"strings"
	"time"

	"github.com/komari-monitor/komari/database/dbcore"
	"github.com/komari-monitor/komari/database/models"
	"github.com/komari-monitor/komari/database/tasks"
	"github.com/komari-monitor/komari/utils"
	"gorm.io/gorm"

	"github.com/google/uuid"
)

func DeleteClient(clientUuid string) error {
	db := dbcore.GetDBInstance()
	err := db.Delete(&models.Client{}, "uuid = ?", clientUuid).Error
	if err != nil {
		return err
	}
	return nil
}

// allowedClientBasicInfoFields strictly whitelists hardware/runtime fields that
// an authenticated agent is allowed to self-report via SaveClientInfo.
// Administrative, billing, and auth fields (token, price, billing_cycle,
// expired_at, traffic_limit, hidden, weight, name, public_remark, remark, etc.)
// are never writable by agents.
var allowedClientBasicInfoFields = map[string]struct{}{
	"cpu_name":           {},
	"virtualization":     {},
	"arch":               {},
	"cpu_cores":          {},
	"cpu_physical_cores": {},
	"os":                 {},
	"kernel_version":     {},
	"gpu_name":           {},
	"ipv4":               {},
	"ipv6":               {},
	"region":             {},
	"mem_total":          {},
	"swap_total":         {},
	"disk_total":         {},
	"version":            {},
}

// FilterClientBasicInfoUpdate filters raw agent-supplied basic info to the
// strict hardware/runtime whitelist.
func FilterClientBasicInfoUpdate(raw map[string]interface{}) map[string]interface{} {
	sanitized := make(map[string]interface{}, len(allowedClientBasicInfoFields)+1)
	for k, v := range raw {
		if _, ok := allowedClientBasicInfoFields[k]; ok {
			sanitized[k] = v
		}
	}
	return sanitized
}

func SaveClientInfo(update map[string]interface{}) error {
	db := dbcore.GetDBInstance()
	clientUUID, ok := update["uuid"].(string)
	if !ok || clientUUID == "" {
		return fmt.Errorf("invalid client UUID")
	}

	sanitized := FilterClientBasicInfoUpdate(update)
	if len(sanitized) == 0 {
		return fmt.Errorf("no valid fields to update")
	}

	sanitized["updated_at"] = models.FromTime(time.Now())

	toFloat64 := func(value interface{}) (float64, bool) {
		switch typed := value.(type) {
		case float64:
			return typed, true
		case float32:
			return float64(typed), true
		case int:
			return float64(typed), true
		case int8:
			return float64(typed), true
		case int16:
			return float64(typed), true
		case int32:
			return float64(typed), true
		case int64:
			return float64(typed), true
		case uint:
			return float64(typed), true
		case uint8:
			return float64(typed), true
		case uint16:
			return float64(typed), true
		case uint32:
			return float64(typed), true
		case uint64:
			return float64(typed), true
		case json.Number:
			parsed, err := typed.Float64()
			if err != nil {
				return 0, false
			}
			return parsed, true
		default:
			return 0, false
		}
	}

	checkOptionalInt := func(name, key string, maxValue float64) error {
		value, exists := sanitized[key]
		if !exists || value == nil {
			return nil
		}

		numericValue, ok := toFloat64(value)
		if !ok || math.IsNaN(numericValue) || math.IsInf(numericValue, 0) {
			return fmt.Errorf("%s must be a valid number", name)
		}
		if numericValue < 0 || numericValue > maxValue {
			return fmt.Errorf("%s must be a valid non-negative number: %v", name, value)
		}
		return nil
	}

	verify := func() error {
		if err := checkOptionalInt("Cpu.Cores", "cpu_cores", math.MaxInt-1); err != nil {
			return err
		}
		if err := checkOptionalInt("Cpu.PhysicalCores", "cpu_physical_cores", math.MaxInt-1); err != nil {
			return err
		}
		if err := checkOptionalInt("Ram.Total", "mem_total", math.MaxInt64-1); err != nil {
			return err
		}
		if err := checkOptionalInt("Swap.Total", "swap_total", math.MaxInt64-1); err != nil {
			return err
		}
		if err := checkOptionalInt("Disk.Total", "disk_total", math.MaxInt64-1); err != nil {
			return err
		}
		return nil
	}

	if err := verify(); err != nil {
		return err
	}

	err := db.Model(&models.Client{}).Where("uuid = ?", clientUUID).Updates(sanitized).Error
	if err != nil {
		return err
	}
	return nil
}

func EditClientName(clientUUID, clientName string) error {
	db := dbcore.GetDBInstance()
	err := db.Model(&models.Client{}).Where("uuid = ?", clientUUID).Update("name", clientName).Error
	if err != nil {
		return err
	}
	return nil
}

func EditClientToken(clientUUID, token string) error {
	db := dbcore.GetDBInstance()
	err := db.Model(&models.Client{}).Where("uuid = ?", clientUUID).Update("token", token).Error
	if err != nil {
		return err
	}
	return nil
}

// CreateClient 创建新客户端
func CreateClient() (clientUUID, token string, err error) {
	db := dbcore.GetDBInstance()
	token = utils.GenerateToken()
	clientUUID = uuid.New().String()

	client := models.Client{
		UUID:      clientUUID,
		Token:     token,
		Name:      "client_" + clientUUID[0:8],
		CreatedAt: models.FromTime(time.Now()),
		UpdatedAt: models.FromTime(time.Now()),
	}

	err = db.Create(&client).Error
	if err != nil {
		return "", "", err
	}
	if err := tasks.AddDefaultOnClientUUID(clientUUID); err != nil {
		log.Println("Failed to apply default-on ping tasks to new client:", err)
	}
	return clientUUID, token, nil
}

func CreateClientWithName(name string) (clientUUID, token string, err error) {
	if name == "" {
		return CreateClient()
	}
	db := dbcore.GetDBInstance()
	token = utils.GenerateToken()
	clientUUID = uuid.New().String()
	client := models.Client{
		UUID:      clientUUID,
		Token:     token,
		Name:      name,
		CreatedAt: models.FromTime(time.Now()),
		UpdatedAt: models.FromTime(time.Now()),
	}

	err = db.Create(&client).Error
	if err != nil {
		return "", "", err
	}
	if err := tasks.AddDefaultOnClientUUID(clientUUID); err != nil {
		log.Println("Failed to apply default-on ping tasks to new client:", err)
	}
	return clientUUID, token, nil
}

/*
// GetAllClients 获取所有客户端配置

	func getAllClients() (clients []models.Client, err error) {
		db := dbcore.GetDBInstance()
		err = db.Find(&clients).Error
		if err != nil {
			return nil, err
		}
		return clients, nil
	}
*/
func GetClientByUUID(uuid string) (client models.Client, err error) {
	db := dbcore.GetDBInstance()
	err = db.Where("uuid = ?", uuid).First(&client).Error
	if err != nil {
		return models.Client{}, err
	}
	return client, nil
}

// GetClientBasicInfo 获取指定 UUID 的客户端基本信息
func GetClientBasicInfo(uuid string) (client models.Client, err error) {
	db := dbcore.GetDBInstance()
	err = db.Where("uuid = ?", uuid).First(&client).Error
	if err != nil {
		if err == gorm.ErrRecordNotFound {
			return models.Client{}, fmt.Errorf("客户端不存在: %s", uuid)
		}
		return models.Client{}, err
	}
	return client, nil
}

func GetClientTokenByUUID(uuid string) (token string, err error) {
	db := dbcore.GetDBInstance()
	var client models.Client
	err = db.Where("uuid = ?", uuid).First(&client).Error
	if err != nil {
		return "", err
	}
	return client.Token, nil
}

func GetAllClientBasicInfo() (clients []models.Client, err error) {
	db := dbcore.GetDBInstance()
	err = db.Find(&clients).Error
	if err != nil {
		return nil, err
	}
	return clients, nil
}

func SaveClient(updates map[string]interface{}) error {
	db := dbcore.GetDBInstance()
	clientUUID, ok := updates["uuid"].(string)
	if !ok || clientUUID == "" {
		return fmt.Errorf("invalid client UUID")
	}

	// 确保更新的字段不为空
	if len(updates) == 0 {
		return fmt.Errorf("no fields to update")
	}

	if v, exists := updates["traffic_limit"]; exists {
		if val, ok := v.(float64); ok {
			if val < 0 || val > math.MaxInt64-1 {
				return fmt.Errorf("traffic_limit must be a valid non-negative int64 value, got %v", val)
			}
		}
	}
	// expired_at：前端传 ISO 字符串（如 "2027-07-22T00:00:00.000Z"），
	// 需转为 LocalTime.Value() 产出的标准格式存入 map，
	// 确保 GORM map 更新写入的格式与 LocalTime.Scan 解析格式完全一致。
	if v, exists := updates["expired_at"]; exists {
		switch val := v.(type) {
		case string:
			val = strings.TrimSpace(val)
			if val == "" {
				// 空字符串 → NULL（清除到期时间，视为"长期"）
				delete(updates, "expired_at")
			} else {
				parsed, err := time.Parse(time.RFC3339, val)
				if err != nil {
					parsed, err = time.Parse(time.RFC3339Nano, val)
				}
				if err != nil {
					parsed, err = time.Parse("2006-01-02T15:04:05", val)
				}
				if err != nil {
					parsed, err = time.Parse("2006-01-02 15:04:05", val)
				}
				if err != nil {
					parsed, err = time.Parse("2006-01-02", val)
				}
				if err != nil {
					return fmt.Errorf("invalid expired_at format: %s", val)
				}
				// 使用 LocalTime.Value() 产出的标准格式，保证读写格式完全一致
				updates["expired_at"] = parsed.In(models.GetAppLocation()).Format("2006-01-02 15:04:05.0000000")
			}
		case nil:
			// nil → 删除 key，GORM 不更新此字段（保持原值或 NULL）
			delete(updates, "expired_at")
		// time.Time、LocalTime 等直接通过
		}
	}

	updates["updated_at"] = time.Now()

	err := db.Model(&models.Client{}).Where("uuid = ?", clientUUID).Updates(updates).Error
	if err != nil {
		return err
	}
	return nil
}

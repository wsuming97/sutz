package config

import (
	"encoding/json"
	"fmt"
	"log/slog"
	"reflect"
	"strings"
	"sync"

	"gorm.io/gorm"
	"gorm.io/gorm/clause"
)

type ConfigItem struct {
	Key   string `gorm:"primaryKey;column:key;type:text"`
	Value string `gorm:"column:value;type:text"` // 存 JSON 字符串
}

func (ConfigItem) TableName() string {
	return "configs"
}

var (
	db          *gorm.DB
	cacheMu     sync.RWMutex
	cacheLoaded bool
	cacheStore  = make(map[string]string)

	SetDb = func(gdb *gorm.DB) {
		db = gdb
		ResetCache()
		if err := db.AutoMigrate(&ConfigItem{}); err != nil {
			panic("failed to migrate config item table: " + err.Error())
		}
	}
)

// ResetCache clears the in-memory write-through config cache.
func ResetCache() {
	cacheMu.Lock()
	cacheLoaded = false
	cacheStore = make(map[string]string)
	cacheMu.Unlock()
}

// SeedCacheForTest populates the in-memory cache without a DB (for offline unit tests).
func SeedCacheForTest(items map[string]string) {
	cacheMu.Lock()
	cacheStore = make(map[string]string, len(items))
	for k, v := range items {
		cacheStore[k] = v
	}
	cacheLoaded = true
	cacheMu.Unlock()
}

func ensureCacheLoaded() error {
	cacheMu.RLock()
	if cacheLoaded {
		cacheMu.RUnlock()
		return nil
	}
	cacheMu.RUnlock()

	if db == nil {
		return fmt.Errorf("config database not initialized")
	}

	var items []ConfigItem
	if err := db.Find(&items).Error; err != nil {
		return err
	}

	cacheMu.Lock()
	if !cacheLoaded {
		cacheStore = make(map[string]string, len(items))
		for _, it := range items {
			cacheStore[it.Key] = it.Value
		}
		cacheLoaded = true
	}
	cacheMu.Unlock()
	return nil
}

func cacheGet(key string) (string, bool, error) {
	if err := ensureCacheLoaded(); err != nil {
		return "", false, err
	}
	cacheMu.RLock()
	v, ok := cacheStore[key]
	cacheMu.RUnlock()
	return v, ok, nil
}

func cacheSetMany(items []ConfigItem) {
	if len(items) == 0 {
		return
	}
	cacheMu.Lock()
	if cacheStore == nil {
		cacheStore = make(map[string]string, len(items))
	}
	for _, it := range items {
		cacheStore[it.Key] = it.Value
	}
	cacheMu.Unlock()
}

// Get 获取原始值 (反序列化为 interface{})
func Get(key string, defaul ...any) (any, error) {
	raw, found, err := cacheGet(key)
	if err != nil {
		return nil, err
	}
	if !found {
		if len(defaul) > 0 {
			v := defaul[0]
			err = Set(key, v)
			return v, err
		}
		return nil, gorm.ErrRecordNotFound
	}

	var val any
	if err := json.Unmarshal([]byte(raw), &val); err != nil {
		if len(defaul) > 0 {
			slog.Warn("corrupt config value, falling back to default", "key", key, "error", err)
			return defaul[0], nil
		}
		return nil, err
	}
	return val, nil
}

// GetAs 获取并转换为指定类型 (泛型)，支持数值类型自动转换
func GetAs[T any](key string, defaul ...any) (T, error) {
	var t T
	raw, found, err := cacheGet(key)
	if err != nil {
		return t, err
	}
	if !found {
		if len(defaul) > 0 {
			if v, ok := defaul[0].(T); ok {
				err = Set(key, v)
				return v, err
			}
			val := reflect.ValueOf(&t).Elem()
			if err := convertAndSet(defaul[0], val); err != nil {
				return t, fmt.Errorf("default value type mismatch: expected %T, got %T", t, defaul[0])
			}
			err = Set(key, t)
			return t, err
		}
		return t, gorm.ErrRecordNotFound
	}

	if err = json.Unmarshal([]byte(raw), &t); err != nil {
		var generic any
		if err2 := json.Unmarshal([]byte(raw), &generic); err2 != nil {
			if len(defaul) > 0 {
				slog.Warn("corrupt config JSON, falling back to default", "key", key, "error", err2)
				if v, ok := defaul[0].(T); ok {
					return v, nil
				}
				val := reflect.ValueOf(&t).Elem()
				if convErr := convertAndSet(defaul[0], val); convErr == nil {
					return t, nil
				}
			}
			return t, err2
		}
		val := reflect.ValueOf(&t).Elem()
		if convErr := convertAndSet(generic, val); convErr != nil {
			if len(defaul) > 0 {
				slog.Warn("corrupt config type, falling back to default", "key", key, "error", convErr)
				if v, ok := defaul[0].(T); ok {
					return v, nil
				}
				if convDefErr := convertAndSet(defaul[0], val); convDefErr == nil {
					return t, nil
				}
			}
			return t, convErr
		}
	}
	return t, nil
}

// GetMany 获取多个配置项，keys 为 map[key]defaultValue
func GetMany(keys map[string]any) (map[string]any, error) {
	result := make(map[string]any, len(keys))
	if len(keys) == 0 {
		return result, nil
	}
	if err := ensureCacheLoaded(); err != nil {
		return nil, err
	}

	foundKeys := make(map[string]bool, len(keys))
	cacheMu.RLock()
	for k := range keys {
		if raw, ok := cacheStore[k]; ok {
			var parsed any
			if err := json.Unmarshal([]byte(raw), &parsed); err == nil {
				result[k] = parsed
				foundKeys[k] = true
			} else {
				slog.Warn("corrupt config value in GetMany, using default", "key", k, "error", err)
			}
		}
	}
	cacheMu.RUnlock()

	var toInsert []ConfigItem
	for k, def := range keys {
		if _, found := foundKeys[k]; !found {
			if def != nil {
				result[k] = def
				jsonBytes, err := json.Marshal(def)
				if err != nil {
					slog.Warn("marshal default value failed", "key", k, "error", err)
					continue
				}
				toInsert = append(toInsert, ConfigItem{
					Key:   k,
					Value: string(jsonBytes),
				})
			}
		}
	}

	if len(toInsert) > 0 && db != nil {
		if err := db.Clauses(clause.OnConflict{
			Columns:   []clause.Column{{Name: "key"}},
			DoUpdates: clause.AssignmentColumns([]string{"value"}),
		}).Create(&toInsert).Error; err != nil {
			slog.Warn("batch insert default config failed", "error", err)
		} else {
			cacheSetMany(toInsert)
		}
	}

	return result, nil
}

// GetManyAs 将多个配置项映射到一个结构体中，json tag 作为 Key
// 支持 default tag 作为默认值，如果数据库中不存在且有 default tag 则写入数据库
// 没有 default tag 的字段使用零值，不写入数据库
func GetManyAs[T any]() (*T, error) {
	var t T
	val := reflect.ValueOf(&t).Elem()
	typ := val.Type()

	type fieldInfo struct {
		index      int
		key        string
		hasDefault bool
		defaultVal string
	}

	fields := make([]fieldInfo, 0)
	keys := make([]string, 0)

	for i := 0; i < val.NumField(); i++ {
		field := typ.Field(i)
		jsonTag := field.Tag.Get("json")
		if jsonTag == "" || jsonTag == "-" {
			continue
		}
		// 解析 json tag，处理 "key,omitempty" 格式
		key := strings.Split(jsonTag, ",")[0]
		if key == "" || key == "-" {
			continue
		}

		defaultTag := field.Tag.Get("default")
		hasDefault := defaultTag != "" || field.Tag.Get("default") == ""
		// 检查是否显式定义了 default tag (即使值为空)
		_, hasDefault = field.Tag.Lookup("default")

		fields = append(fields, fieldInfo{
			index:      i,
			key:        key,
			hasDefault: hasDefault,
			defaultVal: defaultTag,
		})
		keys = append(keys, key)
	}

	if len(keys) == 0 {
		return &t, nil
	}

	if err := ensureCacheLoaded(); err != nil {
		return nil, err
	}

	foundItems := make(map[string]string, len(keys))
	cacheMu.RLock()
	for _, k := range keys {
		if v, ok := cacheStore[k]; ok {
			foundItems[k] = v
		}
	}
	cacheMu.RUnlock()

	var toInsert []ConfigItem

	for _, fi := range fields {
		fieldVal := val.Field(fi.index)
		if !fieldVal.CanSet() {
			continue
		}

		if dbValue, found := foundItems[fi.key]; found {
			if err := unmarshalToField(dbValue, fieldVal); err != nil {
				slog.Warn("unmarshal config failed, falling back to default tag", "key", fi.key, "error", err)
				// Fall back to safe default tag instead of leaving zero value (prevents SM-B6b silent DeleteAll).
				if fi.hasDefault {
					if defErr := parseDefaultToField(fi.defaultVal, fieldVal); defErr != nil {
						slog.Warn("parse fallback default value failed", "key", fi.key, "error", defErr)
					}
				}
			}
		} else if fi.hasDefault {
			if err := parseDefaultToField(fi.defaultVal, fieldVal); err != nil {
				slog.Warn("parse default value failed", "key", fi.key, "error", err)
				continue
			}
			jsonBytes, err := json.Marshal(fieldVal.Interface())
			if err != nil {
				slog.Warn("marshal default value failed", "key", fi.key, "error", err)
				continue
			}
			toInsert = append(toInsert, ConfigItem{
				Key:   fi.key,
				Value: string(jsonBytes),
			})
		}
	}

	if len(toInsert) > 0 && db != nil {
		if err := db.Clauses(clause.OnConflict{
			Columns:   []clause.Column{{Name: "key"}},
			DoUpdates: clause.AssignmentColumns([]string{"value"}),
		}).Create(&toInsert).Error; err != nil {
			slog.Warn("batch insert default config failed", "error", err)
		} else {
			cacheSetMany(toInsert)
		}
	}

	return &t, nil
}

// unmarshalToField 将 JSON 字符串反序列化到字段，支持数值类型转换
func unmarshalToField(jsonStr string, fieldVal reflect.Value) error {
	target := reflect.New(fieldVal.Type()).Interface()
	if err := json.Unmarshal([]byte(jsonStr), target); err != nil {
		// 尝试通用解析后转换
		var generic any
		if err := json.Unmarshal([]byte(jsonStr), &generic); err != nil {
			return err
		}
		return convertAndSet(generic, fieldVal)
	}
	fieldVal.Set(reflect.ValueOf(target).Elem())
	return nil
}

// parseDefaultToField 解析 default tag 值到字段
func parseDefaultToField(defaultVal string, fieldVal reflect.Value) error {
	kind := fieldVal.Kind()

	switch kind {
	case reflect.String:
		fieldVal.SetString(defaultVal)
	case reflect.Bool:
		fieldVal.SetBool(defaultVal == "true" || defaultVal == "1")
	case reflect.Int, reflect.Int8, reflect.Int16, reflect.Int32, reflect.Int64:
		var v int64
		if defaultVal != "" {
			if _, err := fmt.Sscanf(defaultVal, "%d", &v); err != nil {
				// 尝试解析浮点数后转换
				var f float64
				if _, err := fmt.Sscanf(defaultVal, "%f", &f); err != nil {
					return err
				}
				v = int64(f)
			}
		}
		fieldVal.SetInt(v)
	case reflect.Uint, reflect.Uint8, reflect.Uint16, reflect.Uint32, reflect.Uint64:
		var v uint64
		if defaultVal != "" {
			if _, err := fmt.Sscanf(defaultVal, "%d", &v); err != nil {
				var f float64
				if _, err := fmt.Sscanf(defaultVal, "%f", &f); err != nil {
					return err
				}
				v = uint64(f)
			}
		}
		fieldVal.SetUint(v)
	case reflect.Float32, reflect.Float64:
		var v float64
		if defaultVal != "" {
			if _, err := fmt.Sscanf(defaultVal, "%f", &v); err != nil {
				return err
			}
		}
		fieldVal.SetFloat(v)
	default:
		// 对于复杂类型，尝试 JSON 解析
		if defaultVal == "" {
			return nil // 保持零值
		}
		target := reflect.New(fieldVal.Type()).Interface()
		if err := json.Unmarshal([]byte(defaultVal), target); err != nil {
			return err
		}
		fieldVal.Set(reflect.ValueOf(target).Elem())
	}
	return nil
}

// convertAndSet 通用类型转换并设置字段值
func convertAndSet(val any, fieldVal reflect.Value) error {
	if val == nil {
		return nil
	}

	targetType := fieldVal.Type()
	v := reflect.ValueOf(val)

	// 直接类型匹配
	if v.Type().AssignableTo(targetType) {
		fieldVal.Set(v)
		return nil
	}

	// 类型可转换
	if v.Type().ConvertibleTo(targetType) {
		fieldVal.Set(v.Convert(targetType))
		return nil
	}

	// 数值类型特殊处理 (JSON 数字默认解析为 float64)
	if f, ok := val.(float64); ok {
		switch fieldVal.Kind() {
		case reflect.Int, reflect.Int8, reflect.Int16, reflect.Int32, reflect.Int64:
			fieldVal.SetInt(int64(f))
			return nil
		case reflect.Uint, reflect.Uint8, reflect.Uint16, reflect.Uint32, reflect.Uint64:
			fieldVal.SetUint(uint64(f))
			return nil
		case reflect.Float32, reflect.Float64:
			fieldVal.SetFloat(f)
			return nil
		}
	}

	// JSON 回环转换
	b, err := json.Marshal(val)
	if err != nil {
		return err
	}
	target := reflect.New(targetType).Interface()
	if err := json.Unmarshal(b, target); err != nil {
		return err
	}
	fieldVal.Set(reflect.ValueOf(target).Elem())
	return nil
}

func GetAll() (map[string]any, error) {
	if err := ensureCacheLoaded(); err != nil {
		return nil, err
	}
	cacheMu.RLock()
	result := make(map[string]any, len(cacheStore))
	for k, v := range cacheStore {
		var parsed any
		if err := json.Unmarshal([]byte(v), &parsed); err == nil {
			result[k] = parsed
		}
	}
	cacheMu.RUnlock()
	return result, nil
}

// Set 设置单个配置（写库成功同步更新写透缓存）
func Set(key string, value any) error {
	oldVal := map[string]any{}
	if raw, found, err := cacheGet(key); err == nil && found {
		var parsed any
		if err := json.Unmarshal([]byte(raw), &parsed); err == nil {
			oldVal[key] = parsed
		}
	}

	bytes, err := json.Marshal(value)
	if err != nil {
		return err
	}

	item := ConfigItem{
		Key:   key,
		Value: string(bytes),
	}

	if db != nil {
		err = db.Clauses(clause.OnConflict{
			Columns:   []clause.Column{{Name: "key"}},
			DoUpdates: clause.AssignmentColumns([]string{"value"}),
		}).Create(&item).Error
		if err != nil {
			return err
		}
	}
	cacheSetMany([]ConfigItem{item})

	newVal := map[string]any{key: value}
	publishEvent(oldVal, newVal)
	return nil
}

// SetMany 将结构体保存为多个配置项
func SetManyAs[T any](config T) error {
	val := reflect.ValueOf(config)
	if val.Kind() == reflect.Ptr {
		val = val.Elem()
	}

	typ := val.Type()
	var items []ConfigItem

	for i := 0; i < val.NumField(); i++ {
		fieldType := typ.Field(i)
		tag := fieldType.Tag.Get("json")

		if tag == "" || tag == "-" {
			continue
		}

		fieldValue := val.Field(i).Interface()

		bytes, err := json.Marshal(fieldValue)
		if err != nil {
			return fmt.Errorf("marshal field %s failed: %w", fieldType.Name, err)
		}

		items = append(items, ConfigItem{
			Key:   tag,
			Value: string(bytes),
		})
	}

	if len(items) == 0 {
		return nil
	}

	keys := make([]string, 0, len(items))
	newVal := make(map[string]any, len(items))
	for _, it := range items {
		keys = append(keys, it.Key)
		var parsed any
		if err := json.Unmarshal([]byte(it.Value), &parsed); err == nil {
			newVal[it.Key] = parsed
		}
	}

	oldVal := map[string]any{}
	if len(keys) > 0 && ensureCacheLoaded() == nil {
		cacheMu.RLock()
		for _, k := range keys {
			if raw, ok := cacheStore[k]; ok {
				var parsed any
				if err := json.Unmarshal([]byte(raw), &parsed); err == nil {
					oldVal[k] = parsed
				}
			}
		}
		cacheMu.RUnlock()
	}

	if db != nil {
		err := db.Clauses(clause.OnConflict{
			Columns:   []clause.Column{{Name: "key"}},
			DoUpdates: clause.AssignmentColumns([]string{"value"}),
		}).Create(&items).Error
		if err != nil {
			return err
		}
	}
	cacheSetMany(items)

	publishEvent(oldVal, newVal)
	return nil
}

func SetMany(cst map[string]any) error {
	var items []ConfigItem
	for k, v := range cst {
		bytes, err := json.Marshal(v)
		if err != nil {
			return fmt.Errorf("marshal key %s failed: %w", k, err)
		}
		items = append(items, ConfigItem{
			Key:   k,
			Value: string(bytes),
		})
	}
	if len(items) == 0 {
		return nil
	}

	keys := make([]string, 0, len(items))
	newVal := make(map[string]any, len(items))
	for _, it := range items {
		keys = append(keys, it.Key)
		var parsed any
		if err := json.Unmarshal([]byte(it.Value), &parsed); err == nil {
			newVal[it.Key] = parsed
		}
	}

	oldVal := map[string]any{}
	if len(keys) > 0 && ensureCacheLoaded() == nil {
		cacheMu.RLock()
		for _, k := range keys {
			if raw, ok := cacheStore[k]; ok {
				var parsed any
				if err := json.Unmarshal([]byte(raw), &parsed); err == nil {
					oldVal[k] = parsed
				}
			}
		}
		cacheMu.RUnlock()
	}

	if db != nil {
		err := db.Clauses(clause.OnConflict{
			Columns:   []clause.Column{{Name: "key"}},
			DoUpdates: clause.AssignmentColumns([]string{"value"}),
		}).Create(&items).Error
		if err != nil {
			return err
		}
	}
	cacheSetMany(items)

	publishEvent(oldVal, newVal)
	return nil
}

type ConfigEvent struct {
	Old map[string]any
	New map[string]any
}

func (e ConfigEvent) IsChanged(key string) bool {
	oldVal, oldOk := e.Old[key]
	newVal, newOk := e.New[key]
	if !oldOk && !newOk {
		return false
	}
	if oldOk != newOk {
		return true
	}
	return !reflect.DeepEqual(oldVal, newVal)
}

func IsChangedT[T any](e ConfigEvent, key string) (bool, T) {
	changed := e.IsChanged(key)
	var zero T

	val, ok := e.New[key]
	if !ok {
		val, ok = e.Old[key]
		if !ok {
			return changed, zero
		}
	}
	if val == nil {
		return changed, zero
	}

	// Fast path: direct assertion.
	if cast, ok := val.(T); ok {
		return changed, cast
	}

	// Try reflection-based conversion (covers numeric conversions, etc.).
	targetType := reflect.TypeOf((*T)(nil)).Elem()
	v := reflect.ValueOf(val)
	if v.IsValid() {
		if v.Type().AssignableTo(targetType) {
			return changed, v.Interface().(T)
		}
		if v.Type().ConvertibleTo(targetType) {
			converted := v.Convert(targetType)
			return changed, converted.Interface().(T)
		}
	}

	// Fallback: JSON roundtrip for map/struct and other loosely typed values.
	if b, err := json.Marshal(val); err == nil {
		var out T
		if err := json.Unmarshal(b, &out); err == nil {
			return changed, out
		}
	}

	return changed, zero
}

// ConfigSubscriber handles config events
type ConfigSubscriber func(event ConfigEvent)

var (
	subscribersMu sync.RWMutex
	subscribers   []ConfigSubscriber
)

// Subscribe registers a subscriber for all config events.
func Subscribe(subscriber ConfigSubscriber) {
	subscribersMu.Lock()
	defer subscribersMu.Unlock()
	subscribers = append(subscribers, subscriber)
}

// publishEvent notifies all subscribers of a config change.
func publishEvent(oldVal, newVal map[string]any) {
	subscribersMu.RLock()
	defer subscribersMu.RUnlock()
	for _, sub := range subscribers {
		event := ConfigEvent{Old: oldVal, New: newVal}
		go sub(event)
	}
}

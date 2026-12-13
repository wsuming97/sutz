package tasks

import (
	"log"
	"sync"
	"sync/atomic"
	"time"

	"github.com/komari-monitor/komari/database/dbcore"
	"github.com/komari-monitor/komari/database/models"
	"github.com/komari-monitor/komari/utils"
	"gorm.io/gorm"
)

const (
	defaultPingBufferMax  = 10000
	defaultPingFlushEvery = 2 * time.Second
)

// PingBatchBuffer buffers incoming PingRecord writes up to maxSize (dropping
// oldest records under overload) and flushes them in batches.
type PingBatchBuffer struct {
	mu      sync.Mutex
	buf     []models.PingRecord
	maxSize int
	dropped atomic.Int64
	flushFn func([]models.PingRecord) error
}

func NewPingBatchBuffer(maxSize int, flushFn func([]models.PingRecord) error) *PingBatchBuffer {
	if maxSize <= 0 {
		maxSize = defaultPingBufferMax
	}
	return &PingBatchBuffer{
		buf:     make([]models.PingRecord, 0, 256),
		maxSize: maxSize,
		flushFn: flushFn,
	}
}

func (b *PingBatchBuffer) Add(rec models.PingRecord) {
	b.mu.Lock()
	if len(b.buf) >= b.maxSize {
		// Ring drop-oldest policy to protect memory under DB stalls.
		dropN := len(b.buf) - b.maxSize + 1
		copy(b.buf, b.buf[dropN:])
		b.buf = b.buf[:len(b.buf)-dropN]
		b.dropped.Add(int64(dropN))
	}
	b.buf = append(b.buf, rec)
	b.mu.Unlock()
}

func (b *PingBatchBuffer) DroppedCount() int64 {
	return b.dropped.Load()
}

func (b *PingBatchBuffer) Len() int {
	b.mu.Lock()
	n := len(b.buf)
	b.mu.Unlock()
	return n
}

func (b *PingBatchBuffer) Flush() error {
	b.mu.Lock()
	if len(b.buf) == 0 {
		b.mu.Unlock()
		return nil
	}
	batch := b.buf
	b.buf = make([]models.PingRecord, 0, 256)
	b.mu.Unlock()

	if b.flushFn == nil {
		return nil
	}
	if err := b.flushFn(batch); err != nil {
		log.Printf("[ping-batch] failed to flush %d ping records: %v", len(batch), err)
		return err
	}
	return nil
}

var (
	pingBatchOnce   sync.Once
	pingBatchStopCh = make(chan struct{})
	pingBatchStop   sync.Once
	defaultPingBuf  = NewPingBatchBuffer(defaultPingBufferMax, func(batch []models.PingRecord) error {
		db := dbcore.GetDBInstance()
		return db.CreateInBatches(batch, 200).Error
	})
)

func ensurePingBatchWorker() {
	pingBatchOnce.Do(func() {
		go func() {
			ticker := time.NewTicker(defaultPingFlushEvery)
			defer ticker.Stop()
			for {
				select {
				case <-ticker.C:
					_ = defaultPingBuf.Flush()
				case <-pingBatchStopCh:
					_ = defaultPingBuf.Flush()
					return
				}
			}
		}()
	})
}

// FlushPingRecords flushes all buffered ping records to SQLite (call during graceful shutdown).
func FlushPingRecords() error {
	pingBatchStop.Do(func() {
		close(pingBatchStopCh)
	})
	return defaultPingBuf.Flush()
}

// AddPingTask 创建延迟监测任务。defaultOn 表示新加入的服务器是否自动开启此监测。
func AddPingTask(clients []string, defaultOn bool, name string, target, task_type string, interval int) (uint, error) {
	db := dbcore.GetDBInstance()
	normalizedClients := normalizePingClients(models.StringArray(clients))
	task := models.PingTask{
		Clients:   normalizedClients,
		DefaultOn: defaultOn,
		Name:      name,
		Type:      task_type,
		Target:    target,
		Interval:  interval,
	}
	err := db.Transaction(func(tx *gorm.DB) error {
		if err := tx.Create(&task).Error; err != nil {
			return err
		}

		// Append by id to avoid races between concurrent create requests.
		result := tx.Model(&models.PingTask{}).Where("id = ?", task.Id).Update("weight", int(task.Id))
		if result.Error != nil {
			return result.Error
		}
		if result.RowsAffected == 0 {
			return gorm.ErrRecordNotFound
		}

		return nil
	})
	if err != nil {
		return 0, err
	}
	ReloadPingSchedule()
	return task.Id, nil
}

func DeletePingTask(id []uint) error {
	db := dbcore.GetDBInstance()
	result := db.Where("id IN ?", id).Delete(&models.PingTask{})
	if result.RowsAffected == 0 {
		return gorm.ErrRecordNotFound
	}
	ReloadPingSchedule()
	return result.Error
}

// EditPingTask 批量更新延迟监测任务配置（原子事务）。
func EditPingTask(tasks []*models.PingTask) error {
	db := dbcore.GetDBInstance()
	err := db.Transaction(func(tx *gorm.DB) error {
		for _, task := range tasks {
			task.Clients = normalizePingClients(task.Clients)
			// 使用 map 显式更新，避免 GORM struct Updates 跳过 false/0/空切片等零值。
			updates := map[string]interface{}{
				"name":        task.Name,
				"clients":     task.Clients,
				"all_clients": task.DefaultOn,
				"type":        task.Type,
				"target":      task.Target,
				"interval":    task.Interval,
			}
			result := tx.Model(&models.PingTask{}).Where("id = ?", task.Id).Updates(updates)
			if result.Error != nil {
				return result.Error
			}
			if result.RowsAffected == 0 {
				return gorm.ErrRecordNotFound
			}
		}
		return nil
	})
	if err != nil {
		return err
	}
	ReloadPingSchedule()
	return nil
}

// normalizePingClients 保持 clients 字段序列化为 JSON 数组，避免空值变成 null。
func normalizePingClients(clients models.StringArray) models.StringArray {
	if clients == nil {
		return models.StringArray{}
	}
	return clients
}

func GetAllPingTasks() ([]models.PingTask, error) {
	db := dbcore.GetDBInstance()
	var tasks []models.PingTask
	if err := db.Order("weight ASC").Order("id ASC").Find(&tasks).Error; err != nil {
		return nil, err
	}
	return tasks, nil
}

// GetPingTasksByClient 获取指定服务器需要执行的延迟监测任务。
func GetPingTasksByClient(uuid string) []models.PingTask {
	db := dbcore.GetDBInstance()
	var tasks []models.PingTask
	if err := db.Where("clients LIKE ?", `%"`+uuid+`"%`).Find(&tasks).Error; err != nil {
		return nil
	}
	return tasks
}

func UpdatePingTaskOrder(order map[uint]int) error {
	db := dbcore.GetDBInstance()
	err := db.Transaction(func(tx *gorm.DB) error {
		for id, weight := range order {
			result := tx.Model(&models.PingTask{}).Where("id = ?", id).Update("weight", weight)
			if result.Error != nil {
				return result.Error
			}
			if result.RowsAffected == 0 {
				return gorm.ErrRecordNotFound
			}
		}
		return nil
	})
	if err != nil {
		return err
	}
	ReloadPingSchedule()
	return nil
}

func SavePingRecord(record models.PingRecord) error {
	ensurePingBatchWorker()
	defaultPingBuf.Add(record)
	return nil
}

func DeletePingRecordsBefore(before time.Time) error {
	db := dbcore.GetDBInstance()
	err := db.Where("time < ?", models.FromTime(before)).Delete(&models.PingRecord{}).Error
	return err
}

func DeletePingRecords(id []uint) error {
	db := dbcore.GetDBInstance()
	result := db.Where("task_id IN ?", id).Delete(&models.PingRecord{})
	if result.RowsAffected == 0 {
		return gorm.ErrRecordNotFound
	}
	return result.Error
}

func DeleteAllPingRecords() error {
	db := dbcore.GetDBInstance()
	result := db.Exec("DELETE FROM ping_records")
	if result.RowsAffected == 0 {
		return gorm.ErrRecordNotFound
	}
	return result.Error
}
func ReloadPingSchedule() error {
	db := dbcore.GetDBInstance()
	var pingTasks []models.PingTask
	if err := db.Find(&pingTasks).Error; err != nil {
		return err
	}
	return utils.ReloadPingSchedule(pingTasks)
}

// AddDefaultOnClientUUID 在新客户端注册后，把该 UUID 追加到所有 default_on=true 的任务的 clients 中（去重）。
func AddDefaultOnClientUUID(uuid string) error {
	if uuid == "" {
		return nil
	}
	db := dbcore.GetDBInstance()
	var tasks []models.PingTask
	if err := db.Where("all_clients = ?", true).Find(&tasks).Error; err != nil {
		return err
	}
	if len(tasks) == 0 {
		return nil
	}
	changed := false
	for _, task := range tasks {
		exists := false
		for _, c := range task.Clients {
			if c == uuid {
				exists = true
				break
			}
		}
		if exists {
			continue
		}
		next := append(models.StringArray{}, task.Clients...)
		next = append(next, uuid)
		if err := db.Model(&models.PingTask{}).Where("id = ?", task.Id).Update("clients", next).Error; err != nil {
			return err
		}
		changed = true
	}
	if changed {
		return ReloadPingSchedule()
	}
	return nil
}

func GetPingRecords(uuid string, taskId int, start, end time.Time) ([]models.PingRecord, error) {
	db := dbcore.GetDBInstance()
	var records []models.PingRecord
	dbQuery := db.Model(&models.PingRecord{})
	if uuid != "" {
		dbQuery = dbQuery.Where("client = ?", uuid)
	}
	if taskId >= 0 {
		dbQuery = dbQuery.Where("task_id = ?", uint(taskId))
	}
	if err := dbQuery.Where("time >= ? AND time <= ?", models.FromTime(start), models.FromTime(end)).Order("time DESC").Find(&records).Error; err != nil {
		return nil, err
	}
	return records, nil
}

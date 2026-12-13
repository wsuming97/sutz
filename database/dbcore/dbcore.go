package dbcore

import (
	"archive/zip"
	"fmt"
	"io"
	"log"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"

	"github.com/komari-monitor/komari/cmd/flags"
	"github.com/komari-monitor/komari/database/models"
	"github.com/komari-monitor/komari/pkg/config"
	"github.com/komari-monitor/komari/pkg/migrations"
	logutil "github.com/komari-monitor/komari/utils/log"
	"gorm.io/driver/sqlite"
	"gorm.io/gorm"
)

// BuildSQLiteDSN constructs a mattn/go-sqlite3 DSN using only parameters
// supported by github.com/mattn/go-sqlite3 (note: _temp_store is NOT a valid DSN param).
func BuildSQLiteDSN(dbFile string) string {
	params := "_journal_mode=WAL&_busy_timeout=10000&_synchronous=NORMAL&_cache_size=-65536&_txlock=immediate"
	if strings.Contains(dbFile, "?") {
		return dbFile + "&" + params
	}
	return dbFile + "?" + params
}

func zipDirectoryExcluding(srcDir, destZip string, exclude map[string]struct{}) error {
	if err := os.MkdirAll(filepath.Dir(destZip), 0755); err != nil {
		return err
	}
	outFile, err := os.Create(destZip)
	if err != nil {
		return err
	}
	defer outFile.Close()

	zw := zip.NewWriter(outFile)
	defer zw.Close()

	absSrc, err := filepath.Abs(srcDir)
	if err != nil {
		return err
	}

	return filepath.Walk(absSrc, func(p string, info os.FileInfo, walkErr error) error {
		if walkErr != nil {
			return walkErr
		}
		if p == absSrc {
			return nil
		}
		if _, skip := exclude[p]; skip {
			if info.IsDir() {
				return filepath.SkipDir
			}
			return nil
		}
		rel, err := filepath.Rel(absSrc, p)
		if err != nil {
			return err
		}
		if info.IsDir() {
			return nil
		}
		header, err := zip.FileInfoHeader(info)
		if err != nil {
			return err
		}
		header.Name = filepath.ToSlash(rel)
		header.Method = zip.Deflate
		w, err := zw.CreateHeader(header)
		if err != nil {
			return err
		}
		in, err := os.Open(p)
		if err != nil {
			return err
		}
		defer in.Close()
		_, err = io.Copy(w, in)
		return err
	})
}

func removeAllInDirExcept(dir string, keep map[string]struct{}) error {
	entries, err := os.ReadDir(dir)
	if err != nil {
		return err
	}
	for _, e := range entries {
		full := filepath.Join(dir, e.Name())
		absFull, err := filepath.Abs(full)
		if err == nil {
			if _, ok := keep[absFull]; ok {
				continue
			}
		}
		if _, ok := keep[full]; ok {
			continue
		}
		if err := os.RemoveAll(full); err != nil {
			return err
		}
	}
	return nil
}

func unzipToDir(zipPath, destDir string) error {
	zr, err := zip.OpenReader(zipPath)
	if err != nil {
		return err
	}
	defer zr.Close()

	absDest, err := filepath.Abs(destDir)
	if err != nil {
		return err
	}
	for _, f := range zr.File {
		targetPath := filepath.Join(absDest, filepath.FromSlash(f.Name))
		rel, err := filepath.Rel(absDest, targetPath)
		if err != nil || rel == ".." || strings.HasPrefix(rel, ".."+string(os.PathSeparator)) {
			return fmt.Errorf("illegal file path in zip: %s", f.Name)
		}
		if f.FileInfo().IsDir() {
			if err := os.MkdirAll(targetPath, 0755); err != nil {
				return err
			}
			continue
		}
		if err := os.MkdirAll(filepath.Dir(targetPath), 0755); err != nil {
			return err
		}
		rc, err := f.Open()
		if err != nil {
			return err
		}
		out, err := os.Create(targetPath)
		if err != nil {
			rc.Close()
			return err
		}
		if _, err := io.Copy(out, rc); err != nil {
			out.Close()
			rc.Close()
			return err
		}
		out.Close()
		rc.Close()
	}
	return nil
}

func copyFileAtomic(srcPath, dstPath string) error {
	if err := os.MkdirAll(filepath.Dir(dstPath), 0755); err != nil {
		return err
	}
	in, err := os.Open(srcPath)
	if err != nil {
		return err
	}
	defer in.Close()

	tmp, err := os.CreateTemp(filepath.Dir(dstPath), ".restore-*.tmp")
	if err != nil {
		return err
	}
	tmpPath := tmp.Name()
	cleanup := true
	defer func() {
		if cleanup {
			_ = os.Remove(tmpPath)
		}
	}()
	if _, err := io.Copy(tmp, in); err != nil {
		_ = tmp.Close()
		return err
	}
	if err := tmp.Sync(); err != nil {
		_ = tmp.Close()
		return err
	}
	if err := tmp.Close(); err != nil {
		return err
	}
	if err := os.Rename(tmpPath, dstPath); err != nil {
		return err
	}
	cleanup = false
	return nil
}

// ApplyPendingBackup atomically stages and validates <dataDir>/backup.zip,
// maps archived SQLite DB filenames (komari.db / monitor.db / *.db) to the
// configured targetDBFile name, saves a pre-restore backup inside the
// persistent <dataDir>/backups directory, and swaps restored files into place.
func ApplyPendingBackup(dataDir, targetDBFile string) error {
	backupZipPath := filepath.Join(dataDir, "backup.zip")
	if _, err := os.Stat(backupZipPath); os.IsNotExist(err) {
		return nil
	} else if err != nil {
		return err
	}

	absDataDir, err := filepath.Abs(dataDir)
	if err != nil {
		return err
	}
	absBackupZip, err := filepath.Abs(backupZipPath)
	if err != nil {
		return err
	}
	backupsDir := filepath.Join(absDataDir, "backups")

	// 1. Stage & validate archive in a temp dir BEFORE touching existing dataDir.
	stagingDir, err := os.MkdirTemp(absDataDir, ".restore-staging-*")
	if err != nil {
		return fmt.Errorf("create staging dir: %w", err)
	}
	defer os.RemoveAll(stagingDir)

	if err := unzipToDir(absBackupZip, stagingDir); err != nil {
		return fmt.Errorf("extract backup zip to staging: %w", err)
	}
	markupPath := filepath.Join(stagingDir, "komari-backup-markup")
	if _, err := os.Stat(markupPath); err != nil {
		return fmt.Errorf("backup archive missing komari-backup-markup: %w", err)
	}
	_ = os.Remove(markupPath)

	// 2. Locate the DB file inside staging and map it to targetDBFile's basename.
	targetBase := filepath.Base(targetDBFile)
	if targetBase == "" || targetBase == "." || targetBase == string(os.PathSeparator) {
		targetBase = "komari.db"
	}
	stagedTargetDB := filepath.Join(stagingDir, targetBase)
	if _, err := os.Stat(stagedTargetDB); os.IsNotExist(err) {
		candidates := []string{"komari.db", "monitor.db"}
		var foundDB string
		for _, cand := range candidates {
			p := filepath.Join(stagingDir, cand)
			if info, statErr := os.Stat(p); statErr == nil && !info.IsDir() {
				foundDB = p
				break
			}
		}
		if foundDB == "" {
			if entries, readErr := os.ReadDir(stagingDir); readErr == nil {
				for _, e := range entries {
					if !e.IsDir() && strings.HasSuffix(strings.ToLower(e.Name()), ".db") {
						foundDB = filepath.Join(stagingDir, e.Name())
						break
					}
				}
			}
		}
		if foundDB != "" {
			if err := os.Rename(foundDB, stagedTargetDB); err != nil {
				return fmt.Errorf("map restored DB %s -> %s: %w", filepath.Base(foundDB), targetBase, err)
			}
		}
	}

	// 3. Save pre-restore backup inside persistent volume (<dataDir>/backups/).
	if err := os.MkdirAll(backupsDir, 0755); err == nil {
		tsName := time.Now().Format("20060102-150405")
		bakPath := filepath.Join(backupsDir, fmt.Sprintf("pre-restore-%s.zip", tsName))
		exclude := map[string]struct{}{
			absBackupZip: {},
			backupsDir:   {},
			stagingDir:   {},
		}
		if zipErr := zipDirectoryExcluding(absDataDir, bakPath, exclude); zipErr != nil {
			log.Printf("[restore] failed to zip current data: %v", zipErr)
		} else {
			log.Printf("[restore] current data zipped to %s", bakPath)
		}
	}

	// 4. Clean old files in dataDir (preserving backup.zip, backups/, and stagingDir).
	keep := map[string]struct{}{
		absBackupZip: {},
		backupsDir:   {},
		stagingDir:   {},
	}
	if err := removeAllInDirExcept(absDataDir, keep); err != nil {
		return fmt.Errorf("cleanup data dir: %w", err)
	}

	// 5. Move staged entries into dataDir.
	entries, err := os.ReadDir(stagingDir)
	if err != nil {
		return fmt.Errorf("read staging dir: %w", err)
	}
	for _, e := range entries {
		src := filepath.Join(stagingDir, e.Name())
		dst := filepath.Join(absDataDir, e.Name())
		if err := os.Rename(src, dst); err != nil {
			return fmt.Errorf("move restored item %s: %w", e.Name(), err)
		}
	}

	// If targetDBFile points outside dataDir, copy the mapped DB to targetDBFile.
	if targetDBFile != "" {
		absTarget, err := filepath.Abs(targetDBFile)
		if err == nil && filepath.Dir(absTarget) != absDataDir {
			restoredInData := filepath.Join(absDataDir, targetBase)
			if _, statErr := os.Stat(restoredInData); statErr == nil {
				if err := copyFileAtomic(restoredInData, absTarget); err != nil {
					return fmt.Errorf("copy restored DB to %s: %w", absTarget, err)
				}
			}
		}
	}

	// 6. Remove backup.zip now that restore succeeded.
	if err := os.Remove(absBackupZip); err != nil {
		log.Printf("[restore] failed to remove backup.zip: %v", err)
	}
	return nil
}

func cleanupOrphanRowsBeforeForeignKeys(db *gorm.DB) {
	statements := []string{
		`DELETE FROM ping_records WHERE client != '' AND client NOT IN (SELECT uuid FROM clients)`,
		`DELETE FROM task_results WHERE client != '' AND client NOT IN (SELECT uuid FROM clients)`,
		`DELETE FROM offline_notifications WHERE client != '' AND client NOT IN (SELECT uuid FROM clients)`,
		`DELETE FROM sessions WHERE uuid != '' AND uuid NOT IN (SELECT uuid FROM users)`,
	}
	for _, stmt := range statements {
		_ = db.Exec(stmt).Error
	}
}

func ensureUniqueLongTermIndexes(db *gorm.DB) {
	// Deduplicate any pre-existing duplicate (client, time) rows created by the legacy LocalTime mismatch bug.
	_ = db.Exec(`DELETE FROM records_long_term WHERE rowid NOT IN (SELECT MAX(rowid) FROM records_long_term GROUP BY client, time)`).Error
	_ = db.Exec(`DELETE FROM gpu_records_long_term WHERE rowid NOT IN (SELECT MAX(rowid) FROM gpu_records_long_term GROUP BY client, device_index, time)`).Error

	_ = db.Exec(`CREATE INDEX IF NOT EXISTS idx_record_client_time ON records(client, time)`).Error
	_ = db.Exec(`CREATE UNIQUE INDEX IF NOT EXISTS idx_record_lt_client_time_uniq ON records_long_term(client, time)`).Error
	_ = db.Exec(`CREATE INDEX IF NOT EXISTS idx_gpu_record_client_time ON gpu_records(client, time)`).Error
	_ = db.Exec(`CREATE UNIQUE INDEX IF NOT EXISTS idx_gpu_record_lt_client_time_uniq ON gpu_records_long_term(client, device_index, time)`).Error
	_ = db.Exec(`CREATE INDEX IF NOT EXISTS idx_ping_record_client_time ON ping_records(client, time)`).Error
	_ = db.Exec(`CREATE INDEX IF NOT EXISTS idx_logs_time ON logs(time)`).Error
}

var (
	instance *gorm.DB
	once     sync.Once
)

func GetDBInstance() *gorm.DB {
	once.Do(func() {
		var err error

		// 在数据库初始化前执行：如果存在 ./data/backup.zip，则安全执行暂存校验与恢复
		if restoreErr := ApplyPendingBackup("./data", flags.DatabaseFile); restoreErr != nil {
			log.Printf("[restore] failed to apply pending backup: %v", restoreErr)
		}

		logConfig := &gorm.Config{
			Logger: logutil.NewGormLogger(),
		}

		// 根据数据库类型选择不同的连接方式
		switch flags.ApplyDatabaseTypeNormalization() {
		case flags.DatabaseTypeSQLite:
			dsn := BuildSQLiteDSN(flags.DatabaseFile)
			instance, err = gorm.Open(sqlite.Open(dsn), logConfig)
			if err != nil {
				log.Fatalf("Failed to connect to SQLite3 database: %v", err)
			}
			if sqlDB, dbErr := instance.DB(); dbErr == nil {
				// Single connection pool serializes writes cleanly without SQLITE_BUSY
				// and guarantees per-connection PRAGMAs persist.
				sqlDB.SetMaxOpenConns(1)
				sqlDB.SetMaxIdleConns(1)
				sqlDB.SetConnMaxLifetime(0)
			}
			log.Printf("Using SQLite database file: %s", flags.DatabaseFile)
			if err := instance.Exec("PRAGMA journal_mode = WAL;").Error; err != nil {
				log.Printf("Failed to enable WAL mode for SQLite: %v", err)
			}
			instance.Exec("PRAGMA synchronous = NORMAL;")
			instance.Exec("PRAGMA cache_size = -65536;")
			instance.Exec("PRAGMA temp_store = MEMORY;")
			instance.Exec("PRAGMA busy_timeout = 10000;")
			instance.Exec("PRAGMA wal_checkpoint(TRUNCATE);")
		default:
			log.Fatalf("Unsupported database type: %s (supported: %s)", flags.DatabaseType, flags.SupportedDatabaseTypes())
		}

		if err := migrations.Run(migrations.Context{DB: instance}); err != nil {
			log.Fatalf("Failed to run startup migrations: %v", err)
		}
		config.SetDb(instance)

		// 自动迁移模型
		err = instance.AutoMigrate(
			&models.User{},
			&models.Client{},
			&models.Record{},
			&models.GPURecord{},
			&models.Log{},
			&models.Clipboard{},
			&models.LoadNotification{},
			&models.OfflineNotification{},
			&models.TrafficReportNotification{},
			&models.PingRecord{},
			&models.PingTask{},
			&models.OidcProvider{},
			&models.MessageSenderProvider{},
			&models.ThemeConfiguration{},
		)
		if err != nil {
			log.Fatalf("Failed to create tables: %v", err)
		}
		if err = instance.Table("records_long_term").AutoMigrate(&models.Record{}); err != nil {
			log.Printf("Failed to create records_long_term table, it may already exist: %v", err)
		}
		if err = instance.Table("gpu_records_long_term").AutoMigrate(&models.GPURecord{}); err != nil {
			log.Printf("Failed to create gpu_records_long_term table, it may already exist: %v", err)
		}
		if err = instance.AutoMigrate(&models.Session{}); err != nil {
			log.Printf("Failed to create Session table, it may already exist: %v", err)
		}
		if err = instance.AutoMigrate(&models.Task{}, &models.TaskResult{}); err != nil {
			log.Printf("Failed to create Task and TaskResult table, it may already exist: %v", err)
		}

		if flags.IsSQLite() {
			cleanupOrphanRowsBeforeForeignKeys(instance)
			instance.Exec("PRAGMA foreign_keys = ON;")
			ensureUniqueLongTermIndexes(instance)
		}
	})

	return instance
}

// Close checkpoints WAL and cleanly closes the underlying database connection.
func Close() error {
	if instance == nil {
		return nil
	}
	if flags.IsSQLite() {
		_ = instance.Exec("PRAGMA wal_checkpoint(TRUNCATE);").Error
	}
	sqlDB, err := instance.DB()
	if err != nil {
		return err
	}
	return sqlDB.Close()
}

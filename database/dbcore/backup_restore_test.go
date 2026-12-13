package dbcore

import (
	"archive/zip"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestBuildSQLiteDSN_UsesValidParamsWithoutTempStore(t *testing.T) {
	dsn := BuildSQLiteDSN("/app/data/monitor.db")
	for _, req := range []string{
		"_journal_mode=WAL",
		"_busy_timeout=10000",
		"_synchronous=NORMAL",
		"_cache_size=-65536",
		"_txlock=immediate",
	} {
		if !strings.Contains(dsn, req) {
			t.Fatalf("expected DSN %q to contain %q", dsn, req)
		}
	}
	if strings.Contains(dsn, "_temp_store") {
		t.Fatalf("DSN must NOT contain unsupported _temp_store param: %q", dsn)
	}
}

func TestApplyPendingBackup_MapsKomariDBToMonitorDB(t *testing.T) {
	dataDir := t.TempDir()
	monitorDB := filepath.Join(dataDir, "monitor.db")
	if err := os.WriteFile(monitorDB, []byte("OLD_DB_DATA"), 0600); err != nil {
		t.Fatal(err)
	}

	// Build a legacy backup.zip containing komari.db + komari-backup-markup
	zipPath := filepath.Join(dataDir, "backup.zip")
	f, err := os.Create(zipPath)
	if err != nil {
		t.Fatal(err)
	}
	zw := zip.NewWriter(f)
	for name, content := range map[string]string{
		"komari-backup-markup": "ok",
		"komari.db":            "RESTORED_KOMARI_DB",
		"theme/custom/a.txt":   "theme-file",
	} {
		w, err := zw.Create(name)
		if err != nil {
			t.Fatal(err)
		}
		_, _ = w.Write([]byte(content))
	}
	if err := zw.Close(); err != nil {
		t.Fatal(err)
	}
	_ = f.Close()

	// Restore with targetDBFile = .../monitor.db (Docker default SM-B7)
	if err := ApplyPendingBackup(dataDir, monitorDB); err != nil {
		t.Fatalf("ApplyPendingBackup failed: %v", err)
	}

	got, err := os.ReadFile(monitorDB)
	if err != nil {
		t.Fatalf("expected restored monitor.db to exist: %v", err)
	}
	if string(got) != "RESTORED_KOMARI_DB" {
		t.Fatalf("expected monitor.db to contain restored DB, got %q", string(got))
	}
	if _, err := os.Stat(zipPath); !os.IsNotExist(err) {
		t.Fatalf("expected backup.zip to be removed after restore")
	}
	if _, err := os.Stat(filepath.Join(dataDir, "backups")); err != nil {
		t.Fatalf("expected pre-restore safety backup inside persistent dataDir/backups: %v", err)
	}
}

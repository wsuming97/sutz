package tasks

import (
	"testing"

	"github.com/komari-monitor/komari/database/models"
)

func TestPingBatchBuffer_BoundedDropOldestAndFlush(t *testing.T) {
	var flushed []models.PingRecord
	buf := NewPingBatchBuffer(3, func(batch []models.PingRecord) error {
		flushed = append(flushed, batch...)
		return nil
	})

	for i := 1; i <= 5; i++ {
		buf.Add(models.PingRecord{Client: "node-1", TaskId: uint(i), Value: i * 10})
	}
	if buf.Len() != 3 {
		t.Fatalf("expected buffer capped at 3, got %d", buf.Len())
	}
	if buf.DroppedCount() != 2 {
		t.Fatalf("expected 2 oldest records dropped, got %d", buf.DroppedCount())
	}

	if err := buf.Flush(); err != nil {
		t.Fatalf("Flush failed: %v", err)
	}
	if buf.Len() != 0 {
		t.Fatalf("expected empty buffer after flush, got %d", buf.Len())
	}
	if len(flushed) != 3 || flushed[0].TaskId != 3 || flushed[1].TaskId != 4 || flushed[2].TaskId != 5 {
		t.Fatalf("expected newest 3 records (TaskId 3,4,5), got %+v", flushed)
	}
}

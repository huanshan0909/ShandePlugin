package localwatch_test

import (
	"fmt"
	"testing"

	"github.com/shande/shande-switch/core/internal/config"
	"github.com/shande/shande-switch/core/internal/localwatch"
	"github.com/shande/shande-switch/core/internal/storage"
)

func TestLocalWatcherScanAndIdempotency(t *testing.T) {
	tmpDir := t.TempDir()
	cfgMgr, err := config.NewManager(tmpDir)
	if err != nil {
		t.Fatal(err)
	}
	store, err := storage.Open(tmpDir)
	if err != nil {
		t.Fatal(err)
	}
	defer store.Close()

	w := localwatch.NewWatcher(cfgMgr, store, nil)
	n1, err := w.ScanNow()
	if err != nil {
		t.Fatal(err)
	}
	n2, err := w.ScanNow()
	if err != nil {
		t.Fatal(err)
	}
	if n2 != 0 {
		t.Fatalf("expected 0 duplicates on second scan, got %d", n2)
	}
	stats, _ := store.GetOverviewStats(24*30, "")
	fmt.Printf("LocalWatch real scan: ingested=%d total_reqs=%d tokens=%d cache_read=%d cost=$%.4f\n",
		n1, stats.TotalRequests, stats.TotalTokens, stats.TotalCacheRead, stats.TotalCostUSD)
}

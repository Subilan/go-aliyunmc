package timezone

import (
	"testing"
	"time"
)

func TestStartOfDayUsesBusinessZone(t *testing.T) {
	original := time.Local
	time.Local = time.UTC
	t.Cleanup(func() { time.Local = original })

	// 2026-12-01 16:30 UTC is 2026-12-02 00:30 in Asia/Shanghai.
	at := time.Date(2026, 12, 1, 16, 30, 0, 0, time.UTC)
	want := time.Date(2026, 12, 2, 0, 0, 0, 0, Location)
	if got := StartOfDay(at); !got.Equal(want) {
		t.Fatalf("StartOfDay(%v) = %v, want %v", at, got, want)
	}
}

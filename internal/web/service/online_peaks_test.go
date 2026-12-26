package service

import (
	"testing"
	"time"
)

func TestOnlinePeaksSplitTheDaysAtTheViewersMidnight(t *testing.T) {
	midnight := time.Date(2026, 12, 26, 20, 30, 0, 0, time.UTC) // 00:00 in Tehran
	h := newMetricHistory()
	for _, sample := range []struct {
		after time.Duration
		count float64
	}{
		{-25 * time.Hour, 90}, // the day before yesterday
		{-3 * time.Hour, 18},
		{-3*time.Hour + 20*time.Second, 18},
		{-time.Minute, 7},
		{0, 9},
		{2 * time.Hour, 14},
		{3 * time.Hour, 14},
		{4 * time.Hour, 3},
	} {
		h.append("online", midnight.Add(sample.after), sample.count)
	}
	got := h.onlinePeaks(midnight.Unix())
	if got.Yesterday == nil || *got.Yesterday != (OnlinePeak{18, midnight.Add(-3 * time.Hour).Unix()}) {
		t.Errorf("yesterday = %+v, want 18 three hours before midnight", got.Yesterday)
	}
	if got.Today == nil || *got.Today != (OnlinePeak{14, midnight.Add(2 * time.Hour).Unix()}) {
		t.Errorf("today = %+v, want 14, the first time it was reached", got.Today)
	}
	if early := h.onlinePeaks(midnight.Add(24 * time.Hour).Unix()); early.Today != nil {
		t.Errorf("a day without samples has the peak %+v", early.Today)
	}
}

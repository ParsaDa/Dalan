package service

import (
	"math"
	"time"
)

// OnlinePeak is the most clients that were online at once within a day, and when.
type OnlinePeak struct {
	Count int   `json:"count" example:"18"`
	At    int64 `json:"at" example:"1763600000"`
}

// OnlinePeaks compares today with yesterday; a day without any measurement is null.
type OnlinePeaks struct {
	Today     *OnlinePeak `json:"today"`
	Yesterday *OnlinePeak `json:"yesterday"`
}

const oneDay = int64(24 * time.Hour / time.Second)

// OnlinePeaks finds the peaks of the day that began at midnight and of the day before, to the minute.
func (s *ServerService) OnlinePeaks(midnight int64) OnlinePeaks {
	return systemMetrics.onlinePeaks(midnight)
}

func (h *metricHistory) onlinePeaks(midnight int64) OnlinePeaks {
	h.mu.Lock()
	defer h.mu.Unlock()
	online := h.series["online"]
	if online == nil {
		return OnlinePeaks{}
	}
	var peaks OnlinePeaks
	for _, sample := range online.pickTier(2 * oneDay).readSamples() {
		day := &peaks.Today
		if sample.T < midnight {
			day = &peaks.Yesterday
		}
		if sample.T < midnight-oneDay || sample.T >= midnight+oneDay {
			continue
		}
		if count := int(math.Round(sample.V)); *day == nil || count > (*day).Count {
			*day = &OnlinePeak{Count: count, At: sample.T}
		}
	}
	return peaks
}

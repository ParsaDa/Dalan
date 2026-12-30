package speedtest

import (
	"context"
	"testing"
	"time"
)

func TestAnEchoAnsweredInTimeCountsHoweverLateItIsRead(t *testing.T) {
	const took = 90 * time.Millisecond
	for i := range 50 {
		e := wayEcho{sent: time.Now().Add(-5 * time.Second), answered: make(chan time.Duration, 1)}
		e.answered <- took
		if got, ok := e.wait(context.Background()); !ok || got != took {
			t.Fatalf("read %d: wait = %v, %v; want %v, true", i, got, ok, took)
		}
	}
}

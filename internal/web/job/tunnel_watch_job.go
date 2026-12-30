package job

import (
	"github.com/mhsanaei/3x-ui/v3/internal/eventbus"
	"github.com/mhsanaei/3x-ui/v3/internal/logger"
	"github.com/mhsanaei/3x-ui/v3/internal/web/service"
)

// TunnelWatchJob sends a real request through every tunnel, because an engine can report a link as up while
// nothing passes through it.
type TunnelWatchJob struct {
	tunnels service.TunnelService
}

func NewTunnelWatchJob() *TunnelWatchJob { return &TunnelWatchJob{} }

func (j *TunnelWatchJob) Run() {
	j.tunnels.SweepDirect()
	changes, err := j.tunnels.CheckTunnels()
	if err != nil {
		logger.Warning("tunnel watch: read tunnels failed:", err)
		return
	}
	for _, c := range changes {
		event := eventbus.Event{Type: eventbus.EventTunnelDown, Source: c.Tunnel.Name, Data: &eventbus.TunnelHealthData{
			Reason: c.Check.Reason, Error: c.Check.Error, LatencyMs: c.Check.LatencyMs,
		}}
		if c.Up {
			event.Type = eventbus.EventTunnelUp
		}
		if EventBus != nil {
			EventBus.Publish(event)
		}
	}
}

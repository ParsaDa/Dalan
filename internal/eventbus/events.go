package eventbus

import "time"

// EventType identifies the kind of event flowing through the bus.
type EventType string

const (
	// Outbound health (observatory-driven)
	EventOutboundDown EventType = "outbound.down"
	EventOutboundUp   EventType = "outbound.up"

	// Xray core (local)
	EventXrayCrash EventType = "xray.crash"

	// Node health (heartbeat-driven)
	EventNodeDown EventType = "node.down"
	EventNodeUp   EventType = "node.up"

	// System health
	EventCPUHigh    EventType = "cpu.high"
	EventMemoryHigh EventType = "memory.high"

	// Security
	EventLoginAttempt EventType = "login.attempt"

	// Client usage
	EventClientTrafficHigh EventType = "client.traffic.high"

	// Tunnels, judged by a real request through each
	EventTunnelDown EventType = "tunnel.down"
	EventTunnelUp   EventType = "tunnel.up"

	// Certificates
	EventCertExpiring EventType = "cert.expiring"
)

// Event is the unit of information flowing through the bus.
type Event struct {
	Type      EventType
	Source    string    // outbound tag, node name, client email, IP, etc.
	Data      any       // event-specific payload, may be nil
	Timestamp time.Time // when the event was detected
}

// OutboundHealthData carries observatory details for outbound events.
type OutboundHealthData struct {
	Delay int64  // last measured delay in ms, 0 if unknown
	Error string // last error if probe failed, empty if up
}

// NodeHealthData carries heartbeat details for node events.
type NodeHealthData struct {
	NodeId    int
	LatencyMs int
	CpuPct    float64
	MemPct    float64
	XrayState string // "running", "stopped", etc.
	XrayError string
}

// TunnelHealthData carries what the last real request through a tunnel showed.
type TunnelHealthData struct {
	Reason    string // noAnswer or noInternet when it failed
	Error     string
	LatencyMs int64
}

// ReasonKey names the message that explains why the request failed.
func (d TunnelHealthData) ReasonKey() string {
	if d.Reason == "noInternet" {
		return "tgbot.messages.tunnelNoInternet"
	}
	return "tgbot.messages.tunnelNoAnswer"
}

// LoginEventData carries login attempt details.
type LoginEventData struct {
	Username string
	IP       string
	Time     string
	Status   string // "success" or "fail"
	Reason   string
}

// SystemMetricData carries raw system metric values for threshold-based events.
type SystemMetricData struct {
	Percent   float64 // current usage percentage
	Threshold int     // configured threshold
}

// CertificateData describes a stored certificate close to its end.
type CertificateData struct {
	Name     string
	Domains  []string
	DaysLeft int    // negative once it has expired
	Error    string // why the last renewal failed, if it did
}

// ClientTrafficData lists the clients one check found over the traffic limit,
// heaviest first; More counts those left off the list.
type ClientTrafficData struct {
	Clients []ClientTrafficUsage
	More    int
	LimitMB int
	Minutes int
}

// ClientTrafficUsage is the traffic one client used inside the window.
type ClientTrafficUsage struct {
	Email string
	Bytes int64
}

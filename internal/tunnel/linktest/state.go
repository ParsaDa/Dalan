// Package linktest is the two-server connection test: the entry server hands out a link, the exit server uses
// it, and the two bring up a short-lived tunnel for each method of an engine and measure what goes through.
package linktest

// Statuses of a whole test.
const (
	StatusIdle    = "idle"
	StatusRunning = "running"
	StatusDone    = "done"
	StatusFailed  = "failed"
	StatusStopped = "stopped"
)

// Statuses of one method besides StatusRunning, StatusFailed and StatusStopped.
const (
	RowWaiting = "waiting"
	RowOK      = "ok"
	RowSkipped = "skipped"
)

// Steps of a running method; the panel shows them in words.
const (
	StepPrepare  = "prepare"
	StepConnect  = "connect"
	StepPing     = "ping"
	StepLoss     = "loss"
	StepDownload = "download"
	StepUpload   = "upload"
)

// Codes say why a method or a whole test failed, in a word the panel can translate.
const (
	CodeNoAnswer    = "noAnswer"
	CodeNoData      = "noData"
	CodeStart       = "start"
	CodeHelper      = "helper"
	CodePortBusy    = "portBusy"
	CodeNeedsIPv6   = "needsIPv6"
	CodeUnreachable = "unreachable"
	CodeRefused     = "refused"
	CodeBusy        = "busy"
	CodeLost        = "lost"
	CodeVersion     = "version"
	CodeNotThere    = "notInstalledThere"
	CodeOther       = "other"
)

// LinkTestState is everything the panel shows of the connection test on this server.
type LinkTestState struct {
	Engines   []LinkTestEngine  `json:"engines"`
	Responder LinkTestResponder `json:"responder"`
	Test      LinkTestRun       `json:"test"`
}

// LinkTestEngine is an engine the test can measure and the methods it would go through.
type LinkTestEngine struct {
	ID        string           `json:"id" example:"backpack"`
	Label     string           `json:"label" example:"BackPack"`
	Installed bool             `json:"installed" example:"true"`
	Methods   []LinkTestMethod `json:"methods"`
}

// LinkTestMethod is one way to connect two servers: reverse is dialled by the exit server, direct by the entry.
type LinkTestMethod struct {
	Mode   string `json:"mode" example:"reverse"`
	Method string `json:"method" example:"wss"`
}

// LinkTestResponder is the entry end. Rows are those of the test an exit server runs against it, and Peer is
// that server's address while the test runs.
type LinkTestResponder struct {
	Active    bool          `json:"active" example:"true"`
	Engine    string        `json:"engine" example:"backpack"`
	Host      string        `json:"host" example:"203.0.113.10"`
	Port      int           `json:"port" example:"7711"`
	Link      string        `json:"link" example:"dalan-test://eyJoIjoiMjAzLjAuMTEzLjEwIn0"`
	ExpiresAt int64         `json:"expiresAt" example:"1795000000000"`
	Peer      string        `json:"peer" example:"198.51.100.7"`
	Rows      []LinkTestRow `json:"rows"`
}

// LinkTestRun is the exit end: the test this server runs, or its last one.
type LinkTestRun struct {
	Status     string        `json:"status" example:"done"`
	Engine     string        `json:"engine" example:"backpack"`
	Host       string        `json:"host" example:"203.0.113.10"`
	Speed      bool          `json:"speed" example:"true"`
	Rows       []LinkTestRow `json:"rows"`
	Code       string        `json:"code" example:"unreachable"`
	Error      string        `json:"error" example:""`
	StartedAt  int64         `json:"startedAt" example:"1795000000000"`
	FinishedAt int64         `json:"finishedAt" example:"1795000060000"`
}

// LinkTestRow is one method of a test. LossPct is -1 where the method sends lost packets again by itself, so
// no loss can be seen through it. Mbps is the live speed of a running row.
type LinkTestRow struct {
	Mode     string  `json:"mode" example:"reverse"`
	Method   string  `json:"method" example:"wss"`
	Status   string  `json:"status" example:"ok"`
	Step     string  `json:"step" example:"download"`
	PingMs   float64 `json:"pingMs" example:"86.4"`
	JitterMs float64 `json:"jitterMs" example:"1.2"`
	LossPct  float64 `json:"lossPct" example:"0.5"`
	DownMbps float64 `json:"downMbps" example:"212.6"`
	UpMbps   float64 `json:"upMbps" example:"88.9"`
	Mbps     float64 `json:"mbps" example:"190.3"`
	Bytes    int64   `json:"bytes" example:"150700000"`
	Code     string  `json:"code" example:"noAnswer"`
	Detail   string  `json:"detail" example:""`
}

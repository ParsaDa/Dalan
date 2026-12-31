// Package forwarder runs server tunnels on engines that carry a loopback port from the entry end to the
// exit end. Each is one Engine in the registry; today that is the kernel carrier.
package forwarder

import (
	"errors"
	"fmt"
	"slices"
	"strconv"
	"strings"

	"github.com/mhsanaei/3x-ui/v3/internal/database/model"
)

// ForwardingTransport is one way an engine can carry a tunnel; the tunnel's Transport field holds its id.
type ForwardingTransport struct {
	ID    string `json:"id" example:"wss"`
	Label string `json:"label" example:"WebSocket over TLS"`
	// Reverse and Direct say which directions the engine can run this transport in.
	Reverse bool `json:"reverse" example:"true"`
	Direct  bool `json:"direct" example:"true"`
}

// Forward is one port the entry end opens and the exit end delivers to a target of its own.
type Forward struct {
	Listen, Target string
	UDP            bool
}

// Plan is one end of a tunnel as an engine sees it, before the engine writes its own file.
type Plan struct {
	// Name is the file name of the tunnel and Title what the operator calls it.
	Name, Title string
	// Entry is the portal end, where users connect. Listens is the end that opens the control port; the
	// other end dials Host:Port.
	Entry, Listens bool
	Host           string
	Port           int
	Secret         string
	Transport      string
	// Forwards lists the ports the entry end opens and the exit end delivers, the Xray relay first.
	Forwards []Forward
	// Dir is where an engine may keep files of its own for this tunnel, such as a certificate.
	Dir     string
	Options map[string]any
	// RelayPort is the loopback port of the Xray relay, which a carrier also derives its link addresses from.
	RelayPort int
}

// ForwardingSetting is one setting of an engine that the panel lets the operator choose. Both ends read it
// from the tunnel's options, so it is shared through the setup link.
type ForwardingSetting struct {
	Key     string   `json:"key" example:"profile"`
	Label   string   `json:"label" example:"Profile"`
	Choices []string `json:"choices" example:"[\"balanced\",\"ultraspeed\",\"gaming\"]"`
	Default string   `json:"default" example:"balanced"`
	// LabelFa is Label in Persian. Methods are the transports that read the setting; empty means all of them.
	LabelFa string   `json:"labelFa" example:"پروفایل"`
	Methods []string `json:"methods" example:"[\"wss\",\"wssmux\"]"`
	// Optional marks an address that may stay empty.
	Optional bool `json:"optional" example:"false"`
	// Kind is "ip" for an IPv4 address, "text" for free text; empty means a choice among Choices.
	Kind string `json:"kind,omitempty" example:"ip"`
}

// Engine describes one forwarding engine: how to install it, which transports it has and how to write
// the file for each end.
type Engine struct {
	ID, Label  string
	Repo       string
	Pinned     string
	Transports []ForwardingTransport
	Options    []ForwardingSetting
	// Render writes the engine's file for one end; Ext is that file's suffix and Args its command line.
	Render func(p Plan) (string, error)
	Ext    string
	Args   func(config string) []string
	// Check is the command that validates a file without running it; empty when the engine has none.
	Check func(config string) []string
	asset func(version, arch string) (Asset, error)
	// Pins are the SHA-256 sums of the pinned release's files, which Dalan verified when it chose them.
	Pins map[string]string
	// Self marks an engine that is the panel's own binary run with a subcommand: nothing to download.
	Self bool
	// Files are what the engine reads besides Render's file, by the suffix they get after the tunnel's name.
	Files func(p Plan) (map[string]string, error)
	// Relay says where the entry dials the Xray relay and which address beside loopback the exit has to answer
	// it at; nil means loopback at both ends.
	Relay func(t model.ServerTunnel) (dial, door string)
	// Companions are the other files of the release, by the name they get beside the engine; they are placed
	// and rolled back with it, and the engine's Asset says which archive member each one is.
	Companions []string
	// Before and After give the command that sets up and tears down what the engine needs around its process;
	// Env is the environment those commands and the engine get, from the directory of their files.
	Before, After func(binary, name string) []string
	Env           func(dir string) []string
	// Preflight says whether this server can run the engine with a transport; nil means it always can.
	Preflight func(transport string, options map[string]any) error
	// Together and Join run all tunnels of a server in one process, as engine.Supervisor explains.
	Together string
	Join     func(tunnels []model.ServerTunnel, rendered map[string]string) (string, error)
	// Preinstalled engines are put in place by the install script, like BackPack and Rakhsh.
	Preinstalled bool
}

var errNoTransport = errors.New("pick a transport for this engine")

// TransportOf finds a transport of the engine by id.
func (e Engine) TransportOf(id string) (ForwardingTransport, error) {
	if id == "" {
		return ForwardingTransport{}, errNoTransport
	}
	for _, t := range e.Transports {
		if t.ID == id {
			return t, nil
		}
	}
	return ForwardingTransport{}, fmt.Errorf("%s has no transport %q", e.Label, id)
}

// Dials reports whether this end opens the connection to its peer: the exit in a reverse tunnel, the entry
// in a direct one.
func Dials(t model.ServerTunnel) bool {
	return (t.Mode == model.TunnelModeDirect) == (t.Role == model.TunnelRolePortal)
}

// RelayForward is the forward that exposes the Xray relay on loopback at both ends.
func RelayForward(port int) Forward {
	endpoint := "127.0.0.1:" + strconv.Itoa(port)
	return Forward{Listen: endpoint, Target: endpoint}
}

// RelayEndpoints says where the entry end dials the Xray relay of t, and which address beside loopback the
// exit end has to answer it at ("" when the engine delivers to loopback by itself).
func RelayEndpoints(t model.ServerTunnel) (dial, door string) {
	if e, ok := ByID(t.Engine); ok && e.Relay != nil {
		return e.Relay(t)
	}
	return "127.0.0.1:" + strconv.Itoa(t.RelayPort), ""
}

// PlanFor reads one end of a tunnel into the plan an engine renders; dir is the engine's state directory.
func (e Engine) PlanFor(t model.ServerTunnel, dir string) (Plan, error) {
	mode := t.Mode
	if mode == "" {
		mode = model.TunnelModeReverse
	}
	t.Mode = mode
	tr, err := e.TransportOf(t.Transport)
	if err != nil {
		return Plan{}, err
	}
	if mode == model.TunnelModeReverse && !tr.Reverse {
		return Plan{}, fmt.Errorf("%s cannot run %s in a reverse tunnel", e.Label, tr.Label)
	}
	if mode == model.TunnelModeDirect && !tr.Direct {
		return Plan{}, fmt.Errorf("%s cannot run %s in a direct tunnel", e.Label, tr.Label)
	}
	if err := e.checkOptions(t.Options); err != nil {
		return Plan{}, err
	}
	if t.EngineSecret == "" {
		return Plan{}, errors.New("the tunnel has no shared secret")
	}
	if t.Port < 1 || t.Port > 65535 {
		return Plan{}, fmt.Errorf("tunnel port %d is out of range", t.Port)
	}
	p := Plan{
		Name: t.FileName(), Title: t.Name, Entry: t.Role == model.TunnelRolePortal, Listens: !Dials(t),
		Host: t.Address, Port: t.Port, Secret: t.EngineSecret, Transport: t.Transport,
		Dir: dir, Options: t.Options, RelayPort: t.RelayPort,
	}
	if p.Forwards, err = forwardsOf(t); err != nil {
		return Plan{}, err
	}
	return p, nil
}

func (e Engine) checkOptions(options map[string]any) error {
	for key, value := range options {
		i := slices.IndexFunc(e.Options, func(o ForwardingSetting) bool { return o.Key == key })
		if i < 0 {
			return fmt.Errorf("%s has no option %q", e.Label, key)
		}
		choice, ok := value.(string)
		if ok && e.Options[i].Kind == settingKindText {
			continue
		}
		if ok && e.Options[i].Kind == settingKindIP {
			if _, err := parseIPv4(choice); choice != "" && err != nil {
				return fmt.Errorf("%s option %q must be an IPv4 address", e.Label, key)
			}
			continue
		}
		if !ok || (choice != "" && !slices.Contains(e.Options[i].Choices, choice)) {
			return fmt.Errorf("%s option %q must be one of %s", e.Label, key, strings.Join(e.Options[i].Choices, ", "))
		}
	}
	return nil
}

// CheckMethods refuses a setting the chosen transport does not read. Tunnels that are already stored are not
// held to it: the engine leaves such a setting out.
func CheckMethods(t model.ServerTunnel) error {
	e, _ := ByID(t.Engine)
	for _, o := range e.Options {
		v, _ := t.Options[o.Key].(string)
		if v != "" && v != o.Default && !o.appliesTo(t.Transport) {
			return fmt.Errorf("the %s setting applies to %s only", o.Key, strings.Join(o.Methods, ", "))
		}
	}
	return nil
}

func (o ForwardingSetting) appliesTo(transport string) bool {
	return len(o.Methods) == 0 || slices.Contains(o.Methods, transport)
}

func forwardsOf(t model.ServerTunnel) ([]Forward, error) {
	var out []Forward
	if t.RelayPort > 0 {
		out = append(out, RelayForward(t.RelayPort))
	}
	for _, entry := range t.ForwardPorts {
		f, ok := ParseForward(entry)
		if !ok {
			return nil, fmt.Errorf("forwarded port %q is not valid", entry)
		}
		out = append(out, f)
	}
	return out, nil
}

// ParseForward reads "listen=target[/udp]" where each side is a port or host:port.
func ParseForward(entry string) (Forward, bool) {
	listen, target, ok := strings.Cut(entry, "=")
	if !ok {
		return Forward{}, false
	}
	target, udp := strings.CutSuffix(target, "/udp")
	listen, lok := endpoint(listen, "0.0.0.0")
	target, tok := endpoint(target, "127.0.0.1")
	if !lok || !tok {
		return Forward{}, false
	}
	return Forward{Listen: listen, Target: target, UDP: udp}, true
}

func endpoint(s, defaultHost string) (string, bool) {
	host, port := defaultHost, s
	if i := strings.LastIndex(s, ":"); i >= 0 {
		host, port = s[:i], s[i+1:]
	}
	n, err := strconv.Atoi(port)
	if err != nil || n < 1 || n > 65535 || host == "" {
		return "", false
	}
	return host + ":" + strconv.Itoa(n), true
}

// ForwardingEngine is an engine as the panel's forms and API list it.
type ForwardingEngine struct {
	ID         string                `json:"id" example:"carrier"`
	Label      string                `json:"label" example:"Kernel carriers"`
	Pinned     string                `json:"pinned" example:"built in"`
	Transports []ForwardingTransport `json:"transports"`
	Options    []ForwardingSetting   `json:"options"`
}

// Catalog lists every engine with the transports and settings it offers, in the order the panel shows them.
func Catalog() []ForwardingEngine {
	out := make([]ForwardingEngine, 0, len(registry))
	for _, e := range registry {
		options := append([]ForwardingSetting{}, e.Options...)
		for i := range options {
			options[i].Methods = append([]string{}, options[i].Methods...) // [] in JSON, never null
		}
		out = append(out, ForwardingEngine{
			ID: e.ID, Label: e.Label, Pinned: e.Pinned,
			Transports: slices.Clone(e.Transports), Options: options,
		})
	}
	return out
}

// Registry lists the engines in the order the panel offers them.
func Registry() []Engine {
	return slices.Clone(registry)
}

// ByID finds an engine of the registry.
func ByID(id string) (Engine, bool) {
	for _, e := range registry {
		if e.ID == id {
			return e, true
		}
	}
	return Engine{}, false
}

var registry = []Engine{dalanEngine, carrierEngine, ctunnelEngine, dnsEngine}

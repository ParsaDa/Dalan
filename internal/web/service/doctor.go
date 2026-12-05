package service

import (
	"errors"
	"os"
	"os/exec"

	"github.com/mhsanaei/3x-ui/v3/internal/config"
)

// DoctorCheck is one thing tunnels need from this server: ok, warn (works, with less) or bad, with the
// reason and, when the panel can fix it, the action (install:<engine>).
type DoctorCheck struct {
	ID     string `json:"id" example:"packet"`
	Status string `json:"status" example:"bad"`
	Detail string `json:"detail" example:"address family not supported by protocol"`
	Fix    string `json:"fix,omitempty" example:"install:ctunnel"`
}

type doctorProbes struct {
	euid         func() int
	packetSocket func() error
	tun          func() error
	lookPath     func(name string) error
	binWritable  func() error
}

var systemDoctorProbes = doctorProbes{
	euid:         os.Geteuid,
	packetSocket: openPacketSocket,
	tun:          func() error { _, err := os.Stat("/dev/net/tun"); return err },
	lookPath:     func(name string) error { _, err := exec.LookPath(name); return err },
	binWritable: func() error {
		f, err := os.CreateTemp(config.GetBinFolderPath(), ".doctor-*")
		if err != nil {
			return err
		}
		_ = f.Close()
		return os.Remove(f.Name())
	},
}

// DoctorService checks this server for what the tunnel engines need.
type DoctorService struct{}

// Run checks the server now.
func (s *DoctorService) Run() []DoctorCheck {
	tunnels, tor := TunnelService{}, TorService{}
	return runDoctor(systemDoctorProbes, func(id string) (EngineInfo, error) {
		if id == "tor" {
			return tor.EngineInfo()
		}
		return tunnels.EngineInfo(id)
	})
}

func check(id string, err error, failed string) DoctorCheck {
	if err == nil {
		return DoctorCheck{ID: id, Status: "ok"}
	}
	return DoctorCheck{ID: id, Status: failed, Detail: err.Error()}
}

func runDoctor(p doctorProbes, engine func(id string) (EngineInfo, error)) []DoctorCheck {
	var root error
	if p.euid() != 0 {
		root = errors.New("the panel does not run as root")
	}
	checks := []DoctorCheck{
		check("root", root, "bad"),
		check("packet", p.packetSocket(), "bad"),
		check("tun", p.tun(), "bad"),
		check("tool-ip", p.lookPath("ip"), "bad"),
		check("tool-iptables", p.lookPath("iptables"), "bad"),
		check("bin", p.binWritable(), "bad"),
	}
	for _, id := range []string{"backpack", "rakhsh", "ctunnel", "tor"} {
		info, err := engine(id)
		c := DoctorCheck{ID: "engine-" + id, Status: "ok", Detail: info.Version}
		switch {
		case err != nil:
			c.Status, c.Detail = "bad", err.Error()
		case !info.Installed:
			c.Status, c.Detail, c.Fix = "warn", "", "install:"+id
		}
		checks = append(checks, c)
	}
	return checks
}

package config

import (
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"
)

func TestGetPanelVersion(t *testing.T) {
	orig := buildCommit
	t.Cleanup(func() { buildCommit = orig })

	buildCommit = ""
	if got := GetPanelVersion(); got != GetBaseVersion() {
		t.Fatalf("stable build: GetPanelVersion = %q, want %q", got, GetBaseVersion())
	}

	buildCommit = "1d1128cf"
	if got := GetPanelVersion(); got != "dev+1d1128cf" {
		t.Fatalf("dev build: GetPanelVersion = %q, want %q", got, "dev+1d1128cf")
	}

	buildCommit = "1d1128cf945c4615efa05cf41ba7fa766e2ee428"
	if got := GetPanelVersion(); got != "dev+1d1128cf" {
		t.Fatalf("dev build (full sha): GetPanelVersion = %q, want %q", got, "dev+1d1128cf")
	}
}

func TestGetPortOverride(t *testing.T) {
	t.Setenv("PORT", "")
	t.Setenv("DALAN_FRONT_PORT", "")
	tests := []struct {
		name       string
		value      string
		set        bool
		wantPort   int
		configured bool
		wantErr    bool
	}{
		{name: "unset"},
		{name: "empty", value: "", set: true},
		{name: "whitespace", value: "   ", set: true},
		{name: "minimum", value: "1", set: true, wantPort: 1, configured: true},
		{name: "default panel port", value: "2053", set: true, wantPort: 2053, configured: true},
		{name: "surrounding whitespace", value: " 8080 ", set: true, wantPort: 8080, configured: true},
		{name: "maximum", value: "65535", set: true, wantPort: 65535, configured: true},
		{name: "zero", value: "0", set: true, configured: true, wantErr: true},
		{name: "above maximum", value: "65536", set: true, configured: true, wantErr: true},
		{name: "negative", value: "-1", set: true, configured: true, wantErr: true},
		{name: "non-numeric", value: "abc", set: true, configured: true, wantErr: true},
		{name: "decimal", value: "8080.0", set: true, configured: true, wantErr: true},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if tt.set {
				t.Setenv("XUI_PORT", tt.value)
			} else {
				original, existed := os.LookupEnv("XUI_PORT")
				if err := os.Unsetenv("XUI_PORT"); err != nil {
					t.Fatalf("unset XUI_PORT: %v", err)
				}
				t.Cleanup(func() {
					if existed {
						_ = os.Setenv("XUI_PORT", original)
					} else {
						_ = os.Unsetenv("XUI_PORT")
					}
				})
			}

			port, configured, err := GetPortOverride()
			if port != tt.wantPort {
				t.Errorf("port = %d, want %d", port, tt.wantPort)
			}
			if configured != tt.configured {
				t.Errorf("configured = %t, want %t", configured, tt.configured)
			}
			if (err != nil) != tt.wantErr {
				t.Errorf("error = %v, wantErr %t", err, tt.wantErr)
			}
		})
	}
}

func TestDalanVersionIsSeparateFromUpstreamVersion(t *testing.T) {
	if got := GetDalanVersion(); !regexp.MustCompile(`^\d+\.\d+\.\d+$`).MatchString(got) {
		t.Errorf("GetDalanVersion() = %q, want a plain x.y.z version the update check can compare", got)
	}
	if got, want := GetBaseVersion(), strings.TrimSpace(version); got != want {
		t.Errorf("GetBaseVersion() = %q, want the upstream version %q that node protocol gates compare", got, want)
	}
}

func TestTheFrontDoorPortComesFromItsOwnVariableNotThePanelPortOne(t *testing.T) {
	t.Setenv("PORT", "")
	t.Setenv("XUI_PORT", "20530")
	t.Setenv("DALAN_FRONT_PORT", "")
	if _, configured, _ := GetFrontDoorPort(); configured {
		t.Fatal("XUI_PORT alone switched the front door on")
	}
	t.Setenv("DALAN_FRONT_PORT", "8080")
	if port, configured, err := GetFrontDoorPort(); err != nil || !configured || port != 8080 {
		t.Fatalf("GetFrontDoorPort = %d, %v, %v; want 8080", port, configured, err)
	}
	t.Setenv("DALAN_FRONT_PORT", "http")
	if _, _, err := GetFrontDoorPort(); err == nil || !strings.Contains(err.Error(), "DALAN_FRONT_PORT") {
		t.Fatalf("a bad value gave %v, want an error naming DALAN_FRONT_PORT", err)
	}
}

// A platform that names only PORT (Orbit, Railway) runs the binary without the container script,
// so the binary itself must hand that port to the front door and move the panel aside.
func TestThePlatformPortBecomesTheFrontDoorAndMovesThePanelAside(t *testing.T) {
	t.Setenv("XUI_PORT", "")
	t.Setenv("DALAN_FRONT_PORT", "")
	t.Setenv("PORT", "8080")
	if port, configured, err := GetFrontDoorPort(); err != nil || !configured || port != 8080 {
		t.Fatalf("GetFrontDoorPort = %d, %v, %v; want 8080 from PORT", port, configured, err)
	}
	if port, configured, err := GetPortOverride(); err != nil || !configured || port != 20530 {
		t.Fatalf("GetPortOverride = %d, %v, %v; want the panel moved to 20530", port, configured, err)
	}

	t.Setenv("XUI_PORT", "3000")
	if port, _, _ := GetPortOverride(); port != 3000 {
		t.Fatalf("GetPortOverride = %d, want XUI_PORT 3000 to win over the default move", port)
	}

	t.Setenv("DALAN_FRONT_PORT", "9090")
	t.Setenv("XUI_PORT", "")
	if port, _, _ := GetFrontDoorPort(); port != 9090 {
		t.Fatalf("GetFrontDoorPort = %d, want DALAN_FRONT_PORT 9090 to win over PORT", port)
	}
	if _, configured, _ := GetPortOverride(); configured {
		t.Fatal("an explicit DALAN_FRONT_PORT moved the panel, which only PORT may do")
	}
}

func TestGetInitialAdmin(t *testing.T) {
	tests := []struct {
		name, user, pass string
		configured       bool
		wantUser         string
		wantErr          bool
	}{
		{name: "neither set"},
		{name: "both set", user: "owner", pass: "s3cret pass", configured: true, wantUser: "owner"},
		{name: "user is trimmed, password is kept as typed", user: "  owner ", pass: " pw ", configured: true, wantUser: "owner"},
		{name: "only the user", user: "owner", wantErr: true},
		{name: "only the password", pass: "s3cret", wantErr: true},
		{name: "blank user with a password", user: "   ", pass: "s3cret", wantErr: true},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Setenv("DALAN_ADMIN_USER", tt.user)
			t.Setenv("DALAN_ADMIN_PASSWORD", tt.pass)
			user, pass, configured, err := GetInitialAdmin()
			if (err != nil) != tt.wantErr {
				t.Fatalf("error = %v, wantErr %t", err, tt.wantErr)
			}
			if configured != tt.configured || user != tt.wantUser {
				t.Fatalf("got user %q configured %t, want %q %t", user, configured, tt.wantUser, tt.configured)
			}
			if tt.configured && pass != tt.pass {
				t.Fatalf("password = %q, want it unchanged %q", pass, tt.pass)
			}
		})
	}
}

func TestTheBinFolderIsAbsoluteSoEnginesStartedInAnotherFolderFindIt(t *testing.T) {
	dir := t.TempDir()
	t.Chdir(dir)
	for _, env := range []string{"", "engines"} {
		t.Run("XUI_BIN_FOLDER="+env, func(t *testing.T) {
			t.Setenv("XUI_BIN_FOLDER", env)
			want := filepath.Join(dir, "bin")
			if env != "" {
				want = filepath.Join(dir, env)
			}
			if got := GetBinFolderPath(); got != want {
				t.Errorf("GetBinFolderPath() = %q, want %q: a relative path breaks C-Tunnel's helper and Tor's libraries, which run in /etc/x-ui", got, want)
			}
		})
	}
}

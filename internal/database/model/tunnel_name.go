package model

import (
	"crypto/sha256"
	"encoding/hex"
	"regexp"
	"strings"
)

// Letters and digits of any script. What breaks a file path, a shell word or an Xray counter ("a>>>b") stays out.
var (
	tunnelNameRe = regexp.MustCompile(`^[\p{L}\p{N}][\p{L}\p{M}\p{N}\x{200c} ._()+-]{0,63}$`)
	plainNameRe  = regexp.MustCompile(`^[a-z0-9][a-z0-9-]{0,30}$`)
)

// ValidTunnelName says whether a tunnel may be called name.
func ValidTunnelName(name string) bool {
	return tunnelNameRe.MatchString(name) && !strings.HasSuffix(name, " ")
}

// FileName is what the files and the process of a tunnel are called: its name when that is plain, else a short digest.
func (t ServerTunnel) FileName() string {
	if plainNameRe.MatchString(t.Name) {
		return t.Name
	}
	sum := sha256.Sum256([]byte(t.Name))
	return "_" + hex.EncodeToString(sum[:6])
}

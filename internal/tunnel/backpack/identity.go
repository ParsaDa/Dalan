package backpack

import (
	"crypto/ecdh"
	"encoding/base64"
	"encoding/hex"
	"math/big"
	"net"
	"strconv"

	"github.com/google/uuid"

	"github.com/mhsanaei/3x-ui/v3/internal/tunnel/identity"
)

func derive(token, purpose string, size int) []byte { return identity.Derive(token, purpose, size) }

func derivedHex(token, purpose string, size int) string {
	return hex.EncodeToString(derive(token, purpose, size))
}

func derivedUUID(token, purpose string) string {
	id, _ := uuid.FromBytes(derive(token, purpose, 16))
	id[6], id[8] = id[6]&0x0f|0x40, id[8]&0x3f|0x80
	return id.String()
}

func derivedX25519(token, purpose string) *ecdh.PrivateKey {
	key, err := ecdh.X25519().NewPrivateKey(derive(token, purpose, 32))
	if err != nil {
		panic(err) // any 32 bytes are an X25519 key
	}
	return key
}

// The private loopback ports sit between the management (61000-61999) and probe (62900-63399) ports.
const (
	helperPortMin   = 62000
	helperPortCount = 900
)

// HelperPort is the loopback port behind a Vision, XHTTP, Native or MASQUE tunnel, zero for any other.
// Both ends must name the same one, so it comes from the token.
func HelperPort(transport, carrier, token string) int {
	if !isHTTPS(transport) && carrier != carrierMasque {
		return 0
	}
	n := new(big.Int).SetBytes(derive(token, "helper-port", 8))
	return helperPortMin + int(n.Mod(n, big.NewInt(helperPortCount)).Int64())
}

func loopback(port int) string { return net.JoinHostPort("127.0.0.1", strconv.Itoa(port)) }

func rawURL(b []byte) string { return base64.RawURLEncoding.EncodeToString(b) }

func std64(b []byte) string { return base64.StdEncoding.EncodeToString(b) }

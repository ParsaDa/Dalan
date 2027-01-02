// Package dalan is Dalan's own tunnel engine: users' data is cut into records that belong to no connection,
// so any path that is open can carry them and losing one does not cut a user.
package dalan

import (
	"encoding/binary"
	"errors"
	"io"
)

// A record on a path is its length (3 bytes), its kind (1 byte) and its body.
const (
	recPing     = iota + 1
	recAck      // path uint32, records received on it uint64
	recOpen     // stream uint32, forward uint16
	recData     // stream uint32, offset uint64, bytes
	recFin      // stream uint32, final offset uint64
	recReset    // stream uint32
	recWindow   // stream uint32, offset the sender may reach uint64
	recDatagram // number uint64, flow uint32, forward uint16, bytes
	recRetire   // the path gets no new data
	recWorn     // path uint32, bytes it carried until the line slowed it uint64
	recTest     // a test of the ways, as JSON; only for an end whose pings say that it knows it
)

const (
	recHead   = 4
	dataHead  = recHead + 12
	maxChunk  = 16<<10 - 64
	maxRecord = 70 << 10
)

var errBadRecord = errors.New("the other end sent a record this version does not know")

func record(kind byte, body int) []byte {
	b := make([]byte, recHead, recHead+body)
	b[3] = kind
	return b
}

// seal writes the length once the body is complete.
func seal(b []byte) []byte {
	n := len(b) - recHead
	b[0], b[1], b[2] = byte(n>>16), byte(n>>8), byte(n)
	return b
}

func streamRecord(kind byte, id uint32, v uint64) []byte {
	b := binary.BigEndian.AppendUint32(record(kind, 12), id)
	return seal(binary.BigEndian.AppendUint64(b, v))
}

func readRecord(r io.Reader) (kind byte, body []byte, err error) {
	var head [recHead]byte
	if _, err := io.ReadFull(r, head[:]); err != nil {
		return 0, nil, err
	}
	n := int(head[0])<<16 | int(head[1])<<8 | int(head[2])
	if n > maxRecord {
		return 0, nil, errBadRecord
	}
	body = make([]byte, n)
	_, err = io.ReadFull(r, body)
	return head[3], body, err
}

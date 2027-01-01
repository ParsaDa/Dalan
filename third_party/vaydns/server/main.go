// Package server is the server end of a DNS tunnel: vaydns-server without its command line.
package server

import (
	"bytes"
	"cmp"
	"context"
	"encoding/base32"
	"encoding/binary"
	"errors"
	"fmt"
	"hash/maphash"
	"io"
	"math"
	"net"
	"net/netip"
	"os"
	"slices"
	"sync"
	"sync/atomic"
	"syscall"
	"time"

	log "github.com/sirupsen/logrus"

	"github.com/jellydator/ttlcache/v3"
	"github.com/net2share/vaydns/dns"
	"github.com/net2share/vaydns/internal/cut"
	"github.com/net2share/vaydns/internal/datagram"
	"github.com/net2share/vaydns/internal/process"
	"github.com/net2share/vaydns/internal/smux"
	"github.com/net2share/vaydns/internal/survive"
	"github.com/net2share/vaydns/noise"
	"github.com/net2share/vaydns/turbotunnel"
	"github.com/xtaci/kcp-go/v5"
)

const (
	defaultIdleTimeout = 10 * time.Second
	defaultKeepAlive   = 2 * time.Second
	// Bound the pre-smux handshake so half-open KCP sessions cannot linger
	// indefinitely and consume server resources.
	defaultHandshakeTimeout = 15 * time.Second

	// How to set the TTL field in Answer resource records.
	responseTTL = 60

	// How long we may wait for downstream data before sending an empty
	// response. If a query of the client with another question comes in
	// while we are waiting, we'll send an empty response anyway and restart
	// the delay timer for the next response. A repeated query waits for the
	// same response instead.
	//
	// This number should be less than 2 seconds, which in 2019 was reported
	// to be the query timeout of the Quad9 DoH server.
	// https://dnsencryption.info/imc19-doe.html Section 4.2, Finding 2.4
	maxResponseDelay = 1 * time.Second

	// For how long at most only queries of the same client end the wait. If
	// another client has sent one, the wait ends after this time, so that new data
	// goes into a response that is in time. Clients up to v0.2.9 wait 500 ms for a
	// response over UDP, from when they send the query. This is less, because more
	// data may be on its way to them, and the round trip is taken off.
	ownResponseDelay = 400 * time.Millisecond

	// udpReadBuffer is how much the kernel may hold of the queries that arrive while the server
	// is busy. Linux allows twice as much, a bit more than its default, and drops the others. With
	// a larger one, a full server on one processor reads more queries at once than KCP can take. Then
	// it has to drop their packets itself, after most of the work.
	udpReadBuffer = 128 << 10

	// How many copies of sendLoop there are. Clients that share one end the
	// wait of each other's queries.
	numSendLoops = 256

	// How long to wait for a TCP connection to upstream to be established.
	upstreamDialTimeout = 30 * time.Second

	// How long a fallback session can be idle before being torn down.
	fallbackIdleTimeout = 2 * time.Minute

	// How many fallback sessions there can be at the same time. Each has a
	// socket of its own.
	maxFallbackSessions = 4096

	// The UDP payload size that clients announce, and the size of their
	// buffer for responses.
	maxClientPayload = 4096

	// The maximum size of a query.
	maxQuery = 4096

	// The smallest value of -queue-size.
	minQueueSize = 32
)

var (
	// We don't send UDP payloads larger than this, in an attempt to avoid
	// network-layer fragmentation. 1280 is the minimum IPv6 MTU, 40 bytes
	// is the size of an IPv6 header (though without any extension headers),
	// and 8 bytes is the size of a UDP header.
	//
	// Control this value with the -mtu command-line option.
	//
	// https://dnsflagday.net/2020/#message-size-considerations
	// "An EDNS buffer size of 1232 bytes will avoid fragmentation on nearly
	// all current networks."
	//
	// On 2020-04-19, the Quad9 resolver was seen to have a UDP payload size
	// of 1232. Cloudflare's was 1452, and Google's was 4096.
	maxUDPPayload = 1280 - 40 - 8

	// recordType is the only DNS record type that the server answers, or allTypes.
	// Set from the -record-type command-line flag.
	recordType uint16 = dns.RRTypeTXT
)

// base32Encoding is a base32 encoding without padding.
var base32Encoding = base32.StdEncoding.WithPadding(base32.NoPadding)

// ServerStats tracks query processing statistics.
type ServerStats struct {
	total   uint64
	success uint64
}

func (s *ServerStats) incTotal()   { atomic.AddUint64(&s.total, 1) }
func (s *ServerStats) incSuccess() { atomic.AddUint64(&s.success, 1) }
func (s *ServerStats) log() {
	total := atomic.LoadUint64(&s.total)
	success := atomic.LoadUint64(&s.success)
	log.Debugf("stats | total: %d | success: %d", total, success)
}

// handleStream bidirectionally connects a client stream with the TCP address or
// Unix socket upstream. ctx ends with the session of the stream. If the session ends before
// the client has finished, the upstream gets what has arrived and then a reset, so that it does
// not take a part of an upload for all of it. For Unix sockets, see the package cut.
func handleStream(ctx context.Context, sessions *sessionTable, stream *smux.Stream, upstream string, conv uint32) error {
	upstreamConn, err := dialUpstream(ctx, upstream)
	if err != nil {
		if ctx.Err() != nil {
			return nil
		}
		return fmt.Errorf("stream %08x:%d connect upstream: %v", conv, stream.ID(), err)
	}
	guard := cut.NewGuard(upstreamConn)
	defer guard.Close()
	// Once the session has ended, nothing can reach the client. The upstream
	// gets a moment to take what is left, and no more.
	stop := context.AfterFunc(ctx, func() {
		time.AfterFunc(sessions.sessionEndTimeout, func() {
			upstreamConn.SetDeadline(time.Now())
		})
	})
	defer stop()

	var wg sync.WaitGroup
	var closed atomic.Bool // whether we have closed the stream
	var unread atomic.Bool // whether the upstream was still sending when the client took no more
	wg.Add(2)
	go func() {
		defer wg.Done()
		src := &cut.Reader{R: upstreamConn}
		_, err := io.Copy(stream, src)
		// io.EOF is from the stream: the client has closed it. net.ErrClosed is from the other
		// goroutine, when the session has ended.
		if err != nil && err != io.EOF && !errors.Is(err, io.ErrClosedPipe) && !errors.Is(err, os.ErrDeadlineExceeded) && !errors.Is(err, net.ErrClosed) {
			log.Warnf("stream %08x:%d copy stream←upstream: %v", conv, stream.ID(), err)
		}
		if err != nil && src.Err == nil {
			// The client takes no answer any more, but the upstream may not have got all of
			// its data yet. It may not read that either while nobody takes what it sends, so
			// this has a limit.
			unread.Store(true)
			upstreamConn.SetWriteDeadline(time.Now().Add(sessions.finishedTimeout))
			return
		}
		closed.Store(true)
		upstreamConn.CloseRead()
		stream.Close()
	}()
	go func() {
		defer wg.Done()
		stop := watchReader(upstreamConn)
		upstreamErr, streamErr := cut.Copy(upstreamConn, stream)
		if stop() && upstreamErr != nil {
			// The program reads no more, but it can still send, so the stream stays. The rest of the
			// upload is dropped: unread data of some streams would block the whole session.
			upstreamErr, streamErr = cut.Copy(io.Discard, stream)
		}
		err := cmp.Or(upstreamErr, streamErr)
		if err != nil && !errors.Is(err, io.ErrClosedPipe) && !errors.Is(err, os.ErrDeadlineExceeded) {
			log.Warnf("stream %08x:%d copy upstream←stream: %v", conv, stream.ID(), err)
		}
		if errors.Is(upstreamErr, os.ErrDeadlineExceeded) && unread.Load() {
			guard.Close() // it has had enough time
			return
		}
		if streamErr != nil && !closed.Load() || errors.Is(upstreamErr, os.ErrDeadlineExceeded) {
			ctx, cancel := context.WithTimeout(context.Background(), sessions.sessionEndTimeout)
			defer cancel()
			guard.WaitDelivered(ctx)
			guard.Close()
			return
		}
		guard.Finished()
		upstreamConn.CloseWrite()
		if err == nil {
			// The client has closed the stream, so it takes no answer
			// any more.
			upstreamConn.SetReadDeadline(time.Now().Add(sessions.finishedTimeout))
		}
	}()
	wg.Wait()
	stream.Close()
	if unread.Load() {
		// The end of a connection with unread data is a reset, which drops what is on its way.
		ctx, cancel := context.WithTimeout(context.Background(), sessions.finishedTimeout)
		defer cancel()
		guard.WaitDelivered(ctx)
	}

	return nil
}

// acceptStreams wraps a KCP session in a Noise channel and an smux.Session,
// then awaits smux streams. It passes each stream to handleStream.
func acceptStreams(conn *kcp.UDPSession, sessions *sessionTable, privkey []byte, upstream string, keepAlive time.Duration, kcpWindowSize int) error {
	// Put a Noise channel on top of the KCP conn.
	defer sessions.remove(conn)
	rw, err := serverNoiseHandshake(conn, sessions, privkey, defaultHandshakeTimeout)
	if err != nil {
		if !sessions.remove(conn) {
			return errTooManyPending
		}
		return err
	}
	log.Infof("session %08x ready", conn.GetConv())

	// Put an smux session on top of the encrypted Noise channel.
	smuxConfig := smux.DefaultConfig()
	smuxConfig.Version = 2
	smuxConfig.KeepAliveInterval = keepAlive
	smuxConfig.KeepAliveTimeout = math.MaxInt64 // the session table ends it instead
	// Data that an upstream does not take waits in the receive buffer, up to
	// MaxStreamBuffer for each stream. When the 4 MB of MaxReceiveBuffer are used
	// up, all streams of the session are blocked, so a few must not be enough for
	// that. A larger buffer would let every client use more memory. A single upload
	// needs twice what KCP can have under way, at most 150 bytes in each packet,
	// because smux tells the client only after half of the buffer that there is room.
	smuxConfig.MaxStreamBuffer = min(max(256*1024, 2*150*kcpWindowSize), 1024*1024)
	// Clients end a session when no frame begins for some time, and on a slow
	// path, one of 32 KB (the default) takes too long. With its header of 8
	// bytes, a full frame fits into one Noise message of 4096.
	smuxConfig.MaxFrameSize = 4096 - 8
	sess, err := smux.Server(&smuxConn{ReadWriteCloser: rw, conn: conn, sessions: sessions}, smuxConfig)
	if err != nil {
		return err
	}
	defer sess.Close()
	sessions.serve(conn, sess)
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()

	var handled atomic.Int64 // streams, with their connections to the upstream
	closing := make(chan struct{}, maxClosing)
	for {
		stream, err := sess.AcceptStream()
		if err != nil {
			if err, ok := err.(net.Error); ok && err.Temporary() {
				continue
			}
			return err
		}
		// Closing it tells the client, and the connection of its program ends. Close can
		// wait long for the path, and the next streams must not wait for that.
		if handled.Load() >= int64(sessions.maxStreams) {
			sessions.streamsWarning.log(log.Warnf, "session %08x has %d streams open, which is the limit; closing new ones", conn.GetConv(), sessions.maxStreams)
			closing <- struct{}{}
			go func() {
				stream.Close()
				<-closing
			}()
			continue
		}
		handled.Add(1)
		log.Debugf("stream %08x:%d ready", conn.GetConv(), stream.ID())
		go func() {
			defer func() {
				handled.Add(-1) // before Close, which can wait for the path
				log.Debugf("stream %08x:%d closed", conn.GetConv(), stream.ID())
				stream.Close()
			}()
			err := handleStream(ctx, sessions, stream, upstream, conn.GetConv())
			if err != nil {
				log.Warnf("stream %08x:%d handleStream: %v", conn.GetConv(), stream.ID(), err)
			}
		}()
	}
}

// errHandshake is in the error of a session whose Noise handshake failed, which
// anyone can cause.
var errHandshake = errors.New("noise handshake")

// serverNoiseHandshake performs the server-side Noise handshake with a deadline.
// This prevents half-open KCP sessions from hanging forever before smux starts.
func serverNoiseHandshake(conn *kcp.UDPSession, sessions *sessionTable, privkey []byte, timeout time.Duration) (io.ReadWriteCloser, error) {
	conn.SetDeadline(time.Now().Add(timeout))
	// The server writes only once the client's message has checked out.
	rw, err := noise.NewServer(&sessionConn{UDPSession: conn, sessions: sessions}, privkey)
	conn.SetDeadline(time.Time{}) // clear deadline after the handshake
	if err != nil {
		return nil, fmt.Errorf("%w: %v", errHandshake, err)
	}
	return rw, nil
}

// acceptSessions listens for incoming KCP connections and passes them to
// acceptStreams.
func acceptSessions(ln *kcp.Listener, sessions *sessionTable, privkey []byte, mtu int, upstream string, keepAlive time.Duration, kcpWindowSize int) error {
	for {
		conn, err := ln.AcceptKCP()
		if err != nil {
			if err, ok := err.(net.Error); ok && err.Temporary() {
				continue
			}
			return err
		}
		// Permit coalescing the payloads of consecutive sends.
		conn.SetStreamMode(true)
		// Disable the dynamic congestion window (limit only by the
		// maximum of local and remote static windows).
		conn.SetNoDelay(
			0, // default nodelay
			// The interval in ms. A longer one collects more acknowledgements in
			// one answer. The client asks for more after each answer with a packet,
			// so with fewer answers, short downloads get slower.
			10,
			0, // default resend
			1, // nc=1 => congestion window off
		)
		conn.SetWindowSize(kcpWindowSize, kcpWindowSize)
		if rc := conn.SetMtu(mtu); !rc {
			panic(rc)
		}
		sessions.add(conn)
		go func() {
			defer func() {
				log.Debugf("session %08x closed", conn.GetConv())
				conn.Close()
			}()
			err := acceptStreams(conn, sessions, privkey, upstream, keepAlive, kcpWindowSize)
			if errors.Is(err, errTooManyPending) {
				log.Debugf("session %08x: %v", conn.GetConv(), err)
			} else if errors.Is(err, errHandshake) {
				sessions.handshakeWarning.log(log.Warnf, "session %08x accept streams: %v", conn.GetConv(), err)
			} else if err != nil && !errors.Is(err, io.ErrClosedPipe) {
				log.Warnf("session %08x accept streams: %v", conn.GetConv(), err)
			}
		}()
	}
}

// nextPacket reads the next length-prefixed packet from r using the VayDNS
// wire format. It returns io.EOF only when there were 0 bytes remaining to
// read from r. It returns io.ErrUnexpectedEOF when EOF occurs in the middle
// of an encoded packet.
func nextPacket(r *bytes.Reader) ([]byte, error) {
	eof := func(err error) error {
		if err == io.EOF {
			err = io.ErrUnexpectedEOF
		}
		return err
	}

	prefix, err := r.ReadByte()
	if err != nil {
		return nil, err
	}
	p := make([]byte, int(prefix))
	_, err = io.ReadFull(r, p)
	return p, eof(err)
}

// nextPacketDnstt reads the next packet from r using the original dnstt wire
// format with padding awareness. A prefix byte >= 224 indicates padding: the
// value (prefix - 224) gives the number of padding bytes that follow and are
// discarded. A prefix byte < 224 is a data length prefix. This handles both
// data packets (3 bytes padding) and poll packets (8 bytes padding).
func nextPacketDnstt(r *bytes.Reader) ([]byte, error) {
	eof := func(err error) error {
		if err == io.EOF {
			err = io.ErrUnexpectedEOF
		}
		return err
	}

	for {
		prefix, err := r.ReadByte()
		if err != nil {
			return nil, err
		}
		if prefix >= 224 {
			paddingLen := int64(prefix - 224)
			if _, err := io.CopyN(io.Discard, r, paddingLen); err != nil {
				return nil, eof(err)
			}
		} else {
			p := make([]byte, int(prefix))
			_, err = io.ReadFull(r, p)
			return p, eof(err)
		}
	}
}

// The most records, of all four sections together, that we parse in a query. A
// query has one question and at most a few other records.
const maxQueryRecords = 8

// parseQuery parses a DNS message, unless its header announces more records than
// a query has.
func parseQuery(buf []byte) (dns.Message, error) {
	if len(buf) >= 12 {
		records := 0
		for i := 4; i < 12; i += 2 {
			records += int(binary.BigEndian.Uint16(buf[i:]))
		}
		if records > maxQueryRecords {
			return dns.Message{}, fmt.Errorf("%d records in a query", records)
		}
	}
	return dns.MessageFromWireFormat(buf)
}

// isBadVers returns whether resp has the error BADVERS, for which Rcode() is
// dns.RcodeNoError: the upper bits are in the OPT record.
func isBadVers(resp *dns.Message) bool {
	return len(resp.Additional) > 0 && resp.Additional[0].TTL != 0
}

// responseFor constructs a response dns.Message that is appropriate for query.
// Along with the dns.Message, it returns the query's decoded data payload. If
// the returned dns.Message is nil, it means that there should be no response to
// this query. If the returned dns.Message has an Rcode() of dns.RcodeNoError,
// the message is a candidate for for carrying downstream data in a TXT record.
func responseFor(query *dns.Message, domain dns.Name) (*dns.Message, []byte) {
	responsePayloadSize := uint16(maxUDPPayload)
	if int(responsePayloadSize) != maxUDPPayload {
		responsePayloadSize = 0xffff
	}

	resp := &dns.Message{
		ID:       query.ID,
		Flags:    0x8000, // QR = 1, RCODE = no error
		Question: query.Question,
	}

	if query.Flags&0x8000 != 0 {
		// QR != 0, this is not a query. Don't even send a response.
		return nil, nil
	}

	// Check for EDNS(0) support. Include our own OPT RR only if we receive
	// one from the requester.
	// https://tools.ietf.org/html/rfc6891#section-6.1.1
	// "Lack of presence of an OPT record in a request MUST be taken as an
	// indication that the requester does not implement any part of this
	// specification and that the responder MUST NOT include an OPT record
	// in its response."
	for _, rr := range query.Additional {
		if rr.Type != dns.RRTypeOPT {
			continue
		}
		if len(resp.Additional) != 0 {
			// https://tools.ietf.org/html/rfc6891#section-6.1.1
			// "If a query message with more than one OPT RR is
			// received, a FORMERR (RCODE=1) MUST be returned."
			resp.Flags |= dns.RcodeFormatError
			log.Debugf("FORMERR: more than one OPT RR")
			return resp, nil
		}
		resp.Additional = append(resp.Additional, dns.RR{
			Name:  dns.Name{},
			Type:  dns.RRTypeOPT,
			Class: responsePayloadSize, // responder's UDP payload size
			TTL:   0,
			Data:  []byte{},
		})
		additional := &resp.Additional[0]

		version := (rr.TTL >> 16) & 0xff
		if version != 0 {
			// https://tools.ietf.org/html/rfc6891#section-6.1.1
			// "If a responder does not implement the VERSION level
			// of the request, then it MUST respond with
			// RCODE=BADVERS."
			resp.Flags |= dns.ExtendedRcodeBadVers & 0xf
			additional.TTL = (dns.ExtendedRcodeBadVers >> 4) << 24
			log.Debugf("BADVERS: EDNS version %d != 0", version)
			return resp, nil
		}
	}

	// There must be exactly one question.
	if len(query.Question) != 1 {
		resp.Flags |= dns.RcodeFormatError
		log.Debugf("FORMERR: too few or too many questions (%d)", len(query.Question))
		return resp, nil
	}
	question := query.Question[0]
	// Check the name to see if it ends in our chosen domain, and extract
	// all that comes before the domain if it does.
	prefix, ok := question.Name.TrimSuffix(domain)
	if !ok {
		// Not a name we are authoritative for.
		resp.Flags |= dns.RcodeNameError
		log.Debugf("NXDOMAIN: not authoritative for %s", question.Name)
		return resp, nil
	}
	resp.Flags |= 0x0400 // AA = 1

	if query.Opcode() != 0 {
		// We don't support OPCODE != QUERY.
		resp.Flags |= dns.RcodeNotImplemented
		log.Debugf("NOTIMPL: unrecognized OPCODE %d", query.Opcode())
		return resp, nil
	}

	if !isServed(question.Type) {
		// We only support the types that can carry data, or the configured one.
		resp.Flags |= dns.RcodeNameError
		// No log message here; it's common for recursive resolvers to
		// send NS or A queries when the client only asked for a TXT. I
		// suspect this is related to QNAME minimization, but I'm not
		// sure. https://tools.ietf.org/html/rfc7816
		return resp, nil
	}

	encoded := make([]byte, 0, 255)
	for _, label := range prefix {
		encoded = append(encoded, label...)
	}
	for i, c := range encoded {
		if 'a' <= c && c <= 'z' {
			encoded[i] = c - 'a' + 'A'
		}
	}
	payload := make([]byte, base32Encoding.DecodedLen(len(encoded)))
	n, err := base32Encoding.Decode(payload, encoded)
	if err != nil {
		// Base32 error, make like the name doesn't exist.
		resp.Flags |= dns.RcodeNameError
		log.Debugf("NXDOMAIN: base32 decoding: %v", err)
		return resp, nil
	}
	payload = payload[:n]

	return resp, payload
}

// requesterPayloadSize returns the size of responses that a query allows.
func requesterPayloadSize(query *dns.Message) int {
	// https://tools.ietf.org/html/rfc6891#section-6.1.1 "Values lower than
	// 512 MUST be treated as equal to 512."
	size := 512
	for _, rr := range query.Additional {
		if rr.Type == dns.RRTypeOPT {
			size = max(size, int(rr.Class))
		}
	}
	return size
}

// record represents a DNS message appropriate for a response to a previously
// received query, along with metadata necessary for sending the response.
// recvLoop sends instances of record to sendLoop via a channel. sendLoop
// receives instances of record and may fill in the message's Answer section
// before sending it.
type record struct {
	Resp     *dns.Message
	Addr     net.Addr
	ClientID turbotunnel.ClientID
	Answer   *answer   // nil in a response without data, such as an error; it has the domain and the sizes
	Size     int       // the maximum size of the response, or 0 to refuse the query
	TCP      bool      // whether the resolver can ask again over TCP
	OnlyTCP  bool      // whether it must do that to get more
	Repeated bool      // whether the same question came before
	EndWait  time.Time // if not zero, there is only this: when the query before it stops waiting
}

// --- Fallback NAT logic for non-DNS packets ---

// UDPAddrKey is a comparable struct that can be used as a map key to represent
// a net.UDPAddr. It's designed to be highly performant by avoiding allocations.
//
// A net.UDPAddr cannot be a map key directly because its IP field is a slice,
// and slices are not comparable in Go. We solve this by converting the IP
// slice to a fixed-size [16]byte array, which is comparable. A 16-byte
// array can hold both IPv4 and IPv6 addresses.
type UDPAddrKey struct {
	IP   [16]byte
	Port int
	Zone string // For IPv6 link-local addresses
}

// NewAddrKey converts a *net.UDPAddr into a comparable UDPAddrKey.
// This function is designed to be allocation-free.
func NewAddrKey(addr *net.UDPAddr) UDPAddrKey {
	var key UDPAddrKey
	// The IP field in UDPAddr is a slice. We copy its contents into a
	// fixed-size 16-byte array. The IP.To16() method ensures that the
	// IP is in a 16-byte format, suitable for both IPv4 and IPv6.
	// This copy is the key to making the struct comparable.
	copy(key.IP[:], addr.IP.To16())
	key.Port = addr.Port
	key.Zone = addr.Zone
	return key
}

// listenDNS opens the socket for DNS over UDP.
func listenDNS(addr string) (net.PacketConn, error) {
	conn, err := net.ListenPacket("udp", addr)
	if err != nil {
		return nil, err
	}
	if c, ok := conn.(*net.UDPConn); ok {
		c.SetReadBuffer(udpReadBuffer) // the kernel may allow less, which is no error
	}
	return conn, nil
}

// isListenAddr returns whether packets sent to addr come to the server itself,
// which listens on listen. local are the addresses of this machine. As a
// -fallback, such an address would make each packet go around forever.
func isListenAddr(addr, listen *net.UDPAddr, local []net.Addr) bool {
	if addr.Port != listen.Port {
		return false
	}
	if !listen.IP.IsUnspecified() {
		if addr.IP == nil || addr.IP.IsUnspecified() {
			return listen.IP.Equal(net.IPv6loopback) // the system sends such packets to ::1
		}
		return addr.IP.Equal(listen.IP)
	}
	// The server listens on all addresses, IPv4 and IPv6.
	if addr.IP == nil || addr.IP.IsUnspecified() || addr.IP.IsLoopback() {
		return true
	}
	return slices.ContainsFunc(local, func(a net.Addr) bool {
		ipNet, ok := a.(*net.IPNet)
		return ok && ipNet.IP.Equal(addr.IP)
	})
}

// FallbackManager handles forwarding of non-DNS UDP packets using a TTL cache
// to manage client sessions.
type FallbackManager struct {
	sessions     *ttlcache.Cache[UDPAddrKey, net.PacketConn]
	mainConn     net.PacketConn
	fallbackAddr net.Addr

	// Warnings that can come with every packet.
	fullWarning, socketWarning, sendWarning, readWarning, replyWarning limitedWarning
}

// NewFallbackManager creates a new manager for forwarding non-DNS packets.
func NewFallbackManager(mainConn net.PacketConn, fallbackAddr net.Addr) *FallbackManager {
	log.Infof("non-DNS packets will be forwarded to %s", fallbackAddr)

	// Past the capacity, the session that has had no packet from its client
	// for the longest time makes room.
	cache := ttlcache.New(ttlcache.WithTTL[UDPAddrKey, net.PacketConn](fallbackIdleTimeout),
		ttlcache.WithCapacity[UDPAddrKey, net.PacketConn](maxFallbackSessions))
	cache.OnEviction(func(ctx context.Context, reason ttlcache.EvictionReason, i *ttlcache.Item[UDPAddrKey, net.PacketConn]) {
		// This function is called when a client session expires due to
		// inactivity, or makes room for a new one.
		// Closing the connection will cause the corresponding forwardReplies goroutine to exit.
		i.Value().Close()
	})

	// Start a goroutine to clean up expired items from the cache periodically.
	go cache.Start()

	return &FallbackManager{
		sessions:     cache,
		mainConn:     mainConn,
		fallbackAddr: fallbackAddr,
	}
}

// HandlePacket finds or creates a fallback session for the given client address
// and forwards the packet to the fallback server. Activity on a session (i.e.,
// a call to this function) refreshes its timeout.
func (m *FallbackManager) HandlePacket(packet []byte, clientAddr net.Addr) {
	clientKey := NewAddrKey(clientAddr.(*net.UDPAddr))

	// Get the session from the cache. This also refreshes the TTL.
	item := m.sessions.Get(clientKey)
	var proxyConn net.PacketConn

	if item == nil {
		// Session doesn't exist, create a new one. One that has expired may
		// still be in the cache: delete it, or its socket is never closed.
		m.sessions.Delete(clientKey)
		newConn, err := net.ListenPacket("udp", ":0")
		if err != nil {
			m.socketWarning.log(log.Errorf, "failed to create fallback socket for %v: %v", clientKey, err)
			return
		}
		proxyConn = newConn // Use the new connection

		if m.sessions.Len() >= maxFallbackSessions {
			m.fullWarning.log(log.Warnf, "%d fallback sessions, the most there can be: the one that has been silent the longest makes room", maxFallbackSessions)
		}
		// Add the new session to the cache.
		// The TTL is set to the default defined in the cache constructor.
		m.sessions.Set(clientKey, newConn, ttlcache.DefaultTTL)
		log.Debugf("created new fallback session for %s via %s", clientAddr.String(), newConn.LocalAddr())

		// Start a goroutine to forward replies for this new session.
		go m.forwardReplies(newConn, clientAddr)

	} else {
		// Session exists, use the existing connection.
		proxyConn = item.Value()
	}

	// Forward the client's packet to the fallback address.
	_, err := proxyConn.WriteTo(packet, m.fallbackAddr)
	if err != nil {
		m.sendWarning.log(log.Errorf, "fallback write to %s for client %v failed: %v", m.fallbackAddr, clientKey, err)
	}
}

// forwardReplies reads from a session's proxy connection (which receives packets
// from the fallback server) and forwards them to the original client via the
// main server connection. This method runs in its own goroutine for each session
// and exits when the proxy connection is closed by the cache's eviction handler.
func (m *FallbackManager) forwardReplies(proxyConn net.PacketConn, clientAddr net.Addr) {
	defer log.Debugf("ending fallback reply forwarder for %s", clientAddr.String())

	raw, err := proxyConn.(syscall.Conn).SyscallConn()
	if err != nil {
		m.readWarning.log(log.Errorf, "fallback read from proxy conn for %s failed: %v", clientAddr, err)
		return
	}
	for {
		buf, n, err := readReply(proxyConn, raw)
		if err != nil {
			// Error is expected when the connection is closed by the eviction handler.
			// net.ErrClosed is the specific error returned in this case.
			if !errors.Is(err, net.ErrClosed) {
				m.readWarning.log(log.Errorf, "fallback read from proxy conn for %s failed: %v", clientAddr, err)
			}
			return // Exit goroutine.
		}

		// Got a reply from the fallback server. Forward it to the original client.
		_, writeErr := m.mainConn.WriteTo(buf[:n], clientAddr)
		replyBuffers.Put(buf)
		if writeErr != nil {
			m.replyWarning.log(log.Errorf, "fallback write to client %s failed: %v", clientAddr, writeErr)
			// If we can't write to the client, we don't need to do anything special.
			// The session will eventually time out and be cleaned up if the client
			// stops sending packets.
		}
	}
}

// recvLoop repeatedly calls dnsConn.ReadFrom, extracts the packets contained in
// the incoming DNS queries, and puts them on ttConn's incoming queue. Whenever
// a query calls for a response, constructs a partial response and passes it to
// sendLoop over ch. Invalid DNS packets are passed to the FallbackManager.
//
// If wireConfig.ClientIDSize is 0, each client can have a ClientID of 4 or 2 bytes.
func recvLoop(domains *domains, dnsConn survive.Reader, ttConn *turbotunnel.QueuePacketConn, answers *recentAnswers, paths *clientPaths, names *shortNames, ch chan<- *record, fallbackMgr *FallbackManager, stats *ServerStats, wireConfig turbotunnel.WireConfig) error {
	var pause time.Duration       // after the next temporary error
	buf := make([]byte, maxQuery) // nothing keeps a part of it

	for {
		n, addr, err := datagram.ReadFrom(dnsConn, buf)
		if err != nil {
			if err, ok := err.(net.Error); ok && err.Temporary() {
				log.Warnf("ReadFrom temporary error: %v; retrying in %v", err, pause)
				time.Sleep(pause)
				pause = min(max(2*pause, 5*time.Millisecond), time.Second)
				continue
			}
			return err
		}
		pause = 0

		stats.incTotal()

		// Got a packet. Try to parse it as a DNS message.
		query, err := parseQuery(buf[:n])
		if err != nil {
			if fallbackMgr != nil {
				// Packet is not a valid DNS message, forward it if fallback is configured.
				fallbackMgr.HandlePacket(buf[:n], addr)
			} else {
				log.Debugf("cannot parse DNS query from %s: %v", addr, err)
			}
			continue
		}

		size := min(requesterPayloadSize(&query), maxUDPPayload)
		_, overTCP := addr.(*tcpConn)
		if overTCP {
			size = math.MaxUint16
		}

		var name dns.Name
		if len(query.Question) == 1 {
			name = query.Question[0].Name
		}
		list := domains.current.Load()
		domain, prefix, isBelow := list.find(name)
		resp, payload := responseFor(&query, domain.name)
		idSize := wireConfig.ClientIDSize
		if idSize == 0 {
			idSize = idSizeOf(payload)
		}
		var space *answerSpace
		// Whether the query has the whole name of a client, but is not from it: many resolvers ask for
		// each name with another type first, by themselves, and anybody who sees it can repeat it.
		isForeign := false
		if len(payload) >= idSize {
			qtype := query.Question[0].Type
			if space = domain.spaces[formOf(qtype)]; space == nil {
				payload = nil // there is too little room for this type
			} else if recordType == allTypes {
				if who := paths.whoAsks(payload, idSize, qtype, time.Now()); who != fromClient {
					isForeign, payload = who == fromOther, nil
				}
			}
		}
		// Extract the ClientID from the payload.
		var clientID turbotunnel.ClientID
		var ans *answer
		var isSmall, canUseTCP, repeated bool
		if isForeign {
			// The answer has no error and no data. After it, a resolver goes on with the query of
			// the client, whose packets come again with it.
		} else if len(payload) < idSize {
			// Payload is not long enough to contain a ClientID.
			if resp != nil && resp.Rcode() == dns.RcodeNoError && !isBadVers(resp) {
				resp.Flags |= dns.RcodeNameError
				log.Debugf("NXDOMAIN: %d bytes are too short to contain a ClientID", len(payload))
			}
			if resp != nil && resp.Rcode() == dns.RcodeNameError {
				qtype := query.Question[0].Type
				if isBelow && names.exists(domain, prefix, qtype, addr, time.Now()) {
					resp.Flags &^= dns.RcodeNameError // no error, but also no data
				} else if !isBelow && qtype == dns.RRTypeNS && list.isAbove(name) {
					resp.Flags = resp.Flags&^dns.RcodeNameError | 0x0400 // the same, and AA = 1
				}
			}
		} else {
			names.isWhole(domain, prefix, addr, time.Now())
			if !wireConfig.IsDnstt() {
				checkIDSize(payload, idSize, wireConfig)
			}
			question := payload
			clientID = turbotunnel.ClientID(string(payload[:idSize]))
			payload = payload[idSize:]
			now := time.Now()
			var isLate bool
			if size < maxUDPPayload {
				isLate, isSmall, canUseTCP = paths.small(clientID, addr, answers.has(space, question), now)
			} else if !overTCP {
				paths.full(clientID, addr, now)
			}
			if isLate && !nameBased(query.Question[0].Type) {
				// The client may not wait for the answer any more, and
				// would lose the packets in it. Those in the query are
				// old, and an old ACK would tell KCP that the round
				// trip is long. If we refuse the query, the resolver
				// also returns to full-size responses sooner, and does
				// not repeat the query again and again.
				size, payload = 0, nil
				canUseTCP = paths.try(clientID, addr, now)
			} else if ans, repeated = answers.get(space, question, now); repeated {
				payload = nil // KCP has these packets already
			}
			paths.query(clientID, nameLen(name))
			if overTCP {
				paths.arrived(clientID, addr, ans.told.Load())
				paths.overTCP(clientID, now, ans.truncated.Load())
			}
			// Pull out the packets contained in the payload.
			r := bytes.NewReader(payload)
			for {
				var p []byte
				var err error
				if wireConfig.IsDnstt() {
					p, err = nextPacketDnstt(r)
				} else {
					p, err = nextPacket(r)
				}
				if err != nil {
					break
				}
				// Feed the incoming packet to KCP.
				paths.received(clientID, p, now)
				queueKCP(ttConn, p, clientID)
			}
		}
		// If a response is called for, pass it to sendLoop via the channel.
		if resp != nil {
			if ans != nil {
				stats.incSuccess()
			}
			select {
			case ch <- &record{Resp: resp, Addr: addr, ClientID: clientID, Answer: ans, Size: size,
				TCP: canUseTCP, OnlyTCP: isSmall && canUseTCP, Repeated: repeated}:
			default:
			}
		}
	}
}

// fillerLen is how many bytes an empty packet has in an answer.
const fillerLen = 2

// roomForFiller returns how many bytes shorter the packets of KCP must be, so that there is room
// for a filler if answers of the record type can get one.
func roomForFiller(rrType uint16) int {
	if nameBased(rrType) {
		return fillerLen
	}
	return 0
}

// encodeResponsePayload encodes the downstream payload into the DNS response
// Answer section using the record type from the query's Question.
func encodeResponsePayload(rec *record, data []byte, domain dns.Name) error {
	qtype := rec.Resp.Question[0].Type
	switch formOf(qtype) {
	case dns.RRTypeA, dns.RRTypeAAAA:
		chunkSize, encode := 4, dns.EncodeRDataA
		if qtype == dns.RRTypeAAAA {
			chunkSize, encode = 16, dns.EncodeRDataAAAA
		}
		if len(data) > dns.MultiRRCapacity(math.MaxInt, chunkSize) {
			return fmt.Errorf("%d bytes are too much for the records of a response", len(data))
		}
		chunks := encode(data)
		rec.Resp.Answer = make([]dns.RR, len(chunks))
		for i, chunk := range chunks {
			rec.Resp.Answer[i] = dns.RR{
				Name:  rec.Resp.Question[0].Name,
				Type:  qtype,
				Class: rec.Resp.Question[0].Class,
				TTL:   responseTTL,
				Data:  chunk,
			}
		}
	case dns.RRTypeNULL, dns.RRTypePRIVATE:
		rec.Resp.Answer[0].Data = dns.EncodeRDataNULL(data)
	case dns.RRTypeCAA:
		rec.Resp.Answer[0].Data = dns.EncodeRDataCAA(data)
	case dns.RRTypeHTTPS:
		rec.Resp.Answer[0].Data = dns.EncodeRDataHTTPS(data)
	case dns.RRTypeCNAME, dns.RRTypePTR:
		rdata, err := dns.EncodeRDataCNAME(data, domain)
		if err != nil {
			return fmt.Errorf("EncodeRDataCNAME: %w", err)
		}
		rec.Resp.Answer[0].Data = rdata
	case dns.RRTypeNS:
		rdata, err := dns.EncodeRDataNS(data, domain)
		if err != nil {
			return fmt.Errorf("EncodeRDataNS: %w", err)
		}
		rec.Resp.Answer[0].Data = rdata
	case dns.RRTypeMX:
		rdata, err := dns.EncodeRDataMX(data, domain)
		if err != nil {
			return fmt.Errorf("EncodeRDataMX: %w", err)
		}
		rec.Resp.Answer[0].Data = rdata
	case dns.RRTypeSRV:
		rdata, err := dns.EncodeRDataSRV(data, domain)
		if err != nil {
			return fmt.Errorf("EncodeRDataSRV: %w", err)
		}
		rec.Resp.Answer[0].Data = rdata
	default:
		rec.Resp.Answer[0].Data = dns.EncodeRDataTXT(data)
	}
	return nil
}

// sendLoops passes the records from ch on to numSendLoops copies of sendLoop, all
// records of a client to the same one, so that clients do not end the wait of
// each other's queries before ownResponseDelay. Repeated queries end no wait.
//
// Error responses are sent at once. They also end the wait of all queries that
// came from the same resolver: Unbound sends a query of its own for each name
// first, which gets an error, and slows down when the server takes long.
func sendLoops(dnsConn net.PacketConn, paths *clientPaths, ttConn *turbotunnel.QueuePacketConn, sessions *sessionTable, ch <-chan *record) error {
	var loops [numSendLoops]struct {
		ch       chan *record
		waiting  bool      // about the last query; it may have been answered
		until    time.Time // when queries of other clients begin to end the wait
		ending   bool      // whether there was one, so that the wait ends at that time
		resolver netip.Addr
	}
	failed := make(chan error, numSendLoops)
	for i := range loops {
		ch := make(chan *record, cap(ch))
		defer close(ch)
		loops[i].ch = ch
		go func() {
			if err := sendLoop(dnsConn, paths, ttConn, sessions, ch); err != nil {
				failed <- err
			}
		}()
	}
	for {
		var rec *record
		select {
		case rec = <-ch:
		case err := <-failed:
			return err
		}
		if rec == nil {
			return nil
		}
		now, resolver := time.Now(), ipOf(rec.Addr)
		own := -1
		if rec.Answer != nil {
			own = sendLoopOf(rec.ClientID)
		}
		for i := range loops {
			loop := &loops[i]
			if !loop.waiting || i == own || rec.Repeated {
				continue
			}
			until := loop.until
			if rec.Answer == nil && loop.resolver == resolver {
				until = now
			} else if loop.ending {
				continue // the sendLoop knows
			}
			loop.ending, loop.waiting = true, until.After(now)
			select {
			case loop.ch <- &record{EndWait: until}:
			default:
			}
		}
		if rec.Answer == nil {
			if err := sendResponse(dnsConn, paths, rec); err != nil {
				return err
			}
			continue
		}
		loop := &loops[own]
		if !loop.waiting || !rec.Repeated {
			loop.until, loop.ending = now.Add(ownResponseDelay-paths.roundTrip(rec.ClientID)), false
		}
		loop.waiting, loop.resolver = true, resolver
		select {
		case loop.ch <- rec:
		default:
		}
	}
}

var sendLoopSeed = maphash.MakeSeed()

// sendLoopOf returns the index of the sendLoop for a client.
func sendLoopOf(clientID turbotunnel.ClientID) int {
	return int(maphash.String(sendLoopSeed, string(clientID)) % numSendLoops)
}

// sendLoop repeatedly receives records from ch. Those that represent an error
// response, it sends on the network immediately. Those that represent a
// response capable of carrying data, it packs full of as many packets as will
// fit, then sends it. All queries that ask the same question get the same packets.
func sendLoop(dnsConn net.PacketConn, paths *clientPaths, ttConn *turbotunnel.QueuePacketConn, sessions *sessionTable, ch <-chan *record) error {
	var nextRec *record
	var payload bytes.Buffer
	for {
		rec := nextRec
		nextRec = nil

		if rec == nil {
			var ok bool
			rec, ok = <-ch
			if !ok {
				break
			}
		}
		if !rec.EndWait.IsZero() {
			continue
		}

		recs := []*record{rec} // the queries that wait for this answer
		wasReady := rec.Answer != nil && rec.Answer.ready
		if rec.Answer != nil && !rec.Answer.ready {
			// If it's a non-error response, we can fill the Answer
			// section with downstream packets.
			payload.Reset()
			tooSmall := false // the response, even for one packet
			room := rec.room()
			// We loop and bundle as many packets from OutgoingQueue
			// into the response as will fit. Any packet that would
			// overflow the capacity of the DNS response, we stash
			// to be bundled into a future response.
			until := time.Now().Add(maxResponseDelay)
			timer := time.NewTimer(maxResponseDelay)
			for _, p := range sessions.repeats(rec.ClientID, room) {
				payload.Write(binary.BigEndian.AppendUint16(payload.AvailableBuffer(), uint16(len(p))))
				payload.Write(p)
				timer.Reset(0) // the response need not wait
			}
			// missing is clientPaths.missing, but returns nil if this response has no room for the
			// segment. Then the query waits as usual.
			missing := func() ([]byte, time.Duration) {
				p, wait := paths.missing(rec.ClientID, time.Now())
				if p == nil || len(p) > room || !fits(p, room, recs) {
					return nil, 0
				}
				return p, wait
			}
			if p, wait := missing(); p != nil && payload.Len() == 0 {
				until = time.Now().Add(wait)
				timer.Reset(wait)
			}
			unstash, outgoing := ttConn.Unstash(rec.ClientID), ttConn.OutgoingQueue(rec.ClientID)
			lost := sessions.lostOnes(rec.ClientID)
			for {
				var p []byte
				// Prioritize taking a packet first from the
				// stash, then one that was lost, then from the outgoing queue, then
				// finally check for the expiration of the timer
				// or for a receive on ch (indicating a new
				// query that we must respond to).
				select {
				case p = <-unstash: // before all others: the next one that does not fit needs its place
				default:
					select {
					case p = <-lost:
					default:
						select {
						case p = <-lost:
						case p = <-outgoing:
						default:
							select {
							case p = <-lost:
							case p = <-outgoing:
							case <-timer.C:
							case nextRec = <-ch:
								if nextRec == nil {
									break
								}
								if left := time.Until(nextRec.EndWait); left > 0 {
									if payload.Len() == 0 && nextRec.EndWait.Before(until) { // else it is not waiting, or not for so long
										timer.Reset(left)
									}
									nextRec = nil
									continue
								}
								if nextRec.Answer == nil {
									break
								}
								// A repeated query is no reason
								// to end the wait.
								if nextRec.Answer == rec.Answer && len(recs) < maxRepeated {
									recs = append(recs, nextRec)
									nextRec = nil
									continue
								}
								if nextRec.Answer.ready {
									sessions.leavesAgain(nextRec)
									if err := sendResponse(dnsConn, paths, nextRec); err != nil {
										return err
									}
									nextRec = nil
									continue
								}
							}
						}
					}
				}
				if 2+len(p) > rec.Answer.space.sizes[0] {
					// It is for a type with more room, or from before this domain was
					// added, which is longer than the others. It can never go out here,
					// and must not hold up the packets behind it. If the client still
					// needs it, KCP sends it again, perhaps for another query.
					sessions.leaves(p, rec.ClientID, rec.Addr)
					continue
				}
				// We wait for the first packet in a bundle
				// only. The second and later packets must be
				// immediately available or they will be omitted
				// from this bundle.
				timer.Reset(0)

				if len(p) == 0 {
					// timer expired or receive on ch, we
					// are done with this response.
					if payload.Len() == 0 {
						if p, wait := missing(); wait <= 0 {
							payload.Write(p)
						}
					}
					break
				}

				if int(uint16(len(p))) != len(p) {
					panic(len(p))
				}
				alone := sessions.goesAlone(p, rec.ClientID)
				if alone && payload.Len() > 0 {
					ttConn.Stash(p, rec.ClientID)
					break
				}
				length := payload.Len()
				payload.Write(binary.BigEndian.AppendUint16(payload.AvailableBuffer(), uint16(len(p))))
				payload.Write(p)
				if length > 0 && payload.Len() > room || !fits(payload.Bytes(), room, recs) {
					// Stash this packet to send in the next
					// response.
					ttConn.Stash(p, rec.ClientID)
					payload.Truncate(length)
					// The packet may be from a time when the client had
					// sent only shorter names. Then this response stays
					// empty, and the next poll has room for the packet.
					tooSmall = length == 0 && !slices.ContainsFunc(recs, (*record).isFullSize)
					break
				}
				sessionPacketConn{ttConn, sessions}.left(p, rec.ClientID, rec.Addr)
				if alone {
					break
				}
			}
			timer.Stop()
			rec.Answer.payload = bytes.Clone(payload.Bytes()) // without spare capacity
			rec.Answer.ready = !tooSmall
			paths.sentAs(rec.ClientID, rec.Resp.Question[0].Type, rec.Answer.payload)
			rec.Answer.before = paths.sent(rec.ClientID, rec.Answer.payload, time.Now())
			if rec.Answer.before%2 != 0 && nameBased(rec.Resp.Question[0].Type) {
				// See fillers in the client: some networks drop messages with certain
				// words, and the same data always gives the same letters. An empty packet,
				// which is only its length, makes all letters after it other ones.
				if p := append(make([]byte, fillerLen), rec.Answer.payload...); len(p) <= room && fits(p, room, recs) {
					rec.Answer.payload = p
				}
			}
		}

		for i, rec := range recs {
			if i > 0 || wasReady {
				sessions.leavesAgain(rec)
			}
			if err := sendResponse(dnsConn, paths, rec); err != nil {
				return err
			}
		}
	}
	return nil
}

// room returns how much data the largest usual response to the query has. Only a query with an
// Answer has room.
func (rec *record) room() int {
	return rec.Answer.space.sizes[nameLen(rec.Resp.Question[0].Name)]
}

// isFullSize returns whether a response over UDP may be as large as any.
func (rec *record) isFullSize() bool { return rec.Size == maxUDPPayload }

// fits returns whether the resolver can get a response with data for at least one
// of recs, which ask the same question. room is how much fits into a full-size one.
func fits(data []byte, room int, recs []*record) bool {
	size := 0
	for _, rec := range recs {
		// If the resolver never accepts more, only TCP can carry the data. Otherwise,
		// it waits for a query that has room for it, because this one may get lost.
		if rec.OnlyTCP || rec.Size > maxUDPPayload || rec.isFullSize() && len(data) <= room {
			return true
		}
		size = max(size, rec.Size)
	}
	if size == maxUDPPayload {
		return false
	}
	buf, err := recs[0].response(data, recs[0].Answer.space.domain)
	return err == nil && len(buf) <= size
}

// response returns the response with data.
func (rec *record) response(data []byte, domain dns.Name) ([]byte, error) {
	rec.Resp.Answer = []dns.RR{
		{
			Name:  rec.Resp.Question[0].Name,
			Type:  rec.Resp.Question[0].Type,
			Class: rec.Resp.Question[0].Class,
			TTL:   responseTTL,
			Data:  nil, // will be filled in below
		},
	}
	if err := encodeResponsePayload(rec, data, domain); err != nil {
		return nil, err
	}
	return rec.Resp.WireFormat()
}

// otherBorders returns the response buf, whose data was sent before, with the borders between the
// strings of the TXT record at other places. Some networks silently drop messages that have
// certain bytes in a row, and then the same data would never arrive. A border between them, which
// is the length of the next string, breaks the row.
//
// We do not know the bytes, so there are as many borders as possible, and they move each time. With
// one after every 6 bytes, which is what fits beside a full packet, a row of three bytes is broken
// after at most three attempts. This needs most of -mtu, but some networks lose responses that are
// larger than usual, see payloadSizes. So only every second repetition is larger, and from the
// sixth one on, when the usual ones have not arrived either, three of four.
func (rec *record) otherBorders(buf []byte) ([]byte, error) {
	data := rec.Answer.payload
	isLarge := func(before int) bool { return before%2 == 0 || before > 6 && before%4 == 3 }
	round := 0 // how many larger ones there were
	for i := 2; i < rec.Answer.before; i++ {
		if isLarge(i) {
			round++
		}
	}
	stringsFor := func(n int) int { return max((n+254)/255, 1) } // how many EncodeRDataTXT makes
	limit := maxUDPPayload
	if !isLarge(rec.Answer.before) {
		limit = len(buf) - len(data) - stringsFor(len(data)) + rec.room() + stringsFor(rec.room())
	}
	most := stringsFor(len(data)) + min(limit, rec.Size) - len(buf)
	if most <= stringsFor(len(data))+1 {
		return buf, nil
	}
	n := (len(data) + most - 2) / (most - 1) // the first string can be a short one more
	n += n % 2                               // even, because the borders move by 2 bytes
	if n == 4 {
		n = 6 // there is less room beside a query with data, and both must have the same places
	}
	// After all even places come the odd ones: the length n can be a part of the row itself.
	first := (2*round + 2*round/n) % n
	var rdata []byte
	if first > 0 && first < len(data) {
		rdata, data = append([]byte{byte(first)}, data[:first]...), data[first:]
	}
	for s := range slices.Chunk(data, n) {
		rdata = append(append(rdata, byte(len(s))), s...)
	}
	rec.Resp.Answer[0].Data = rdata
	return rec.Resp.WireFormat()
}

// sendResponse sends one response. It returns an error only if dnsConn is closed.
func sendResponse(dnsConn net.PacketConn, paths *clientPaths, rec *record) error {
	var buf []byte
	var err error
	if rec.Answer == nil {
		buf, err = rec.Resp.WireFormat()
	} else if rec.Answer.ready {
		buf, err = rec.response(rec.Answer.payload, rec.Answer.space.domain)
		if err == nil && rec.Answer.before > 0 && rec.Resp.Question[0].Type == dns.RRTypeTXT {
			buf, err = rec.otherBorders(buf)
		}
	}
	if err == nil && (len(buf) == 0 || len(buf) > rec.Size) {
		rec.Resp.Answer = nil
		if rec.TCP || rec.Answer != nil && (rec.Answer.truncated.Load() != nil || paths.tryNew(rec.ClientID, rec.Addr, time.Now())) {
			// The resolver has to ask again over TCP. If the same answer was truncated before, that
			// response may have got lost.
			// https://tools.ietf.org/html/rfc2181#section-9
			rec.Resp.Flags |= 0x0200 // TC = 1
			if now := time.Now(); rec.Answer != nil {
				rec.Answer.truncated.CompareAndSwap(nil, &now)
				rec.Answer.tell(rec.Addr)
				paths.toldToUseTCP(rec.ClientID, now)
				paths.toldNetwork(rec.ClientID, rec.Addr, now)
			}
			log.Debugf("truncated: the response needs more than %d bytes", rec.Size)
		} else {
			rec.Resp.Flags |= dns.RcodeFormatError
			log.Debugf("FORMERR: the response needs more than %d bytes", rec.Size)
		}
		buf, err = rec.Resp.WireFormat()
	}
	if err != nil {
		log.Errorf("encode response: %v", err)
		return nil
	}

	if conn, ok := rec.Addr.(*tcpConn); ok {
		conn.respond(buf)
		return nil
	}
	_, err = dnsConn.WriteTo(buf, rec.Addr)
	if err != nil {
		if errors.Is(err, net.ErrClosed) {
			return err
		}
		if err, ok := err.(net.Error); ok && err.Temporary() {
			temporaryResponseWarning.log(log.Warnf, "WriteTo temporary error: %v", err)
		} else {
			responseWarning.log(log.Warnf, "WriteTo error: %v", err)
		}
	}
	return nil
}

// maxNameLen is the most octets that a name can have.
const maxNameLen = 255

// classicSize is the limit of DNS over UDP without EDNS. A resolver cannot state a smaller one.
// https://tools.ietf.org/html/rfc1035#section-4.2.1
const classicSize = 512

// nameLen returns how many octets a name has in a DNS message.
func nameLen(name dns.Name) int {
	n := 1 // the end of the name
	for _, label := range name {
		n += 1 + len(label)
	}
	return n
}

// nameOf returns a name of n octets, at least 3.
func nameOf(n int) dns.Name {
	var name dns.Name
	for n--; n > 0; n -= 1 + len(name[len(name)-1]) {
		size := min(n, 64)
		if n-size == 1 {
			size-- // the last label needs two octets
		}
		name = append(name, bytes.Repeat([]byte("A"), size-1))
	}
	return name
}

// maxPayload returns how many bytes of data fit into a response of this type and of at
// most limit bytes to a query with a name of so many octets. It counts them, because building
// responses for all lengths of a name takes up to 100 MB of memory. The tests compare
// it with responses like those that clients get.
func maxPayload(rrType uint16, limit, octets int, domain dns.Name) int {
	// The header, the question and the OPT record always take the same. Each answer
	// has a pointer to the name and 10 bytes before its data.
	room := limit - 12 - (octets + 4) - (1 + 10)
	const answer = 2 + 10
	size := 0
	switch formOf(rrType) {
	case dns.RRTypeA:
		size = dns.MultiRRCapacity(room/(answer+4), 4)
	case dns.RRTypeAAAA:
		size = dns.MultiRRCapacity(room/(answer+16), 16)
	case dns.RRTypeNULL, dns.RRTypePRIVATE:
		size = room - answer
	case dns.RRTypeCAA:
		size = room - answer - 2 - len("issue") // the flags, the length of the tag and the tag
	case dns.RRTypeHTTPS:
		size = room - answer - len(dns.EncodeRDataHTTPS(nil))
	case dns.RRTypeCNAME, dns.RRTypeNS, dns.RRTypeMX, dns.RRTypeSRV, dns.RRTypePTR:
		// The longest name for the data is reached first. It has the data in base32,
		// with a length before each 63 characters, and then the domain.
		room = maxNameLen - nameLen(domain)
		size = (room - (room+63)/64) * 5 / 8
	default: // TXT, with a length before each 255 bytes
		room -= answer
		size = room - (room+255)/256
	}
	return max(size, 0)
}

// payloadSizes holds how many bytes of data to put into a response at most, for each
// length of the name in the query.
//
// It is what fits beside the longest name, whatever the name is, as in all servers up to
// v0.2.9. So the responses to shorter names stay smaller than -mtu. With the room of short
// names, downloads would be faster, but some networks lose larger responses without an
// error. A tunnel that has worked there would still connect, and then downloads would stop.
// Only some responses with data that was sent before use the room, see otherBorders.
//
// Only with a -mtu of up to classicSize do responses use all of it, because the longest
// name would take half of that.
type payloadSizes [maxNameLen + 1]int

// There are the same sizes for all of the types, those of the one with the least room.
func newPayloadSizes(types []uint16, domain dns.Name) *payloadSizes {
	var sizes payloadSizes
	for n := range sizes {
		longest := maxNameLen
		if maxUDPPayload <= classicSize {
			longest = n
		}
		sizes[n] = leastPayload(types, maxUDPPayload, longest, domain)
	}
	return &sizes
}

// leastPayload returns the least maxPayload of these types.
func leastPayload(types []uint16, limit, octets int, domain dns.Name) int {
	least := math.MaxInt
	for _, t := range types {
		least = min(least, maxPayload(t, limit, octets, domain))
	}
	return least
}

// mtu returns the size of the largest packet that fits, with its length in 2 bytes, into
// the response to a query with a name of so many octets.
func (s *payloadSizes) mtu(nameLen int) int { return s[nameLen] - 2 }

// usualNameLen is the length of the names of a client with the default -max-qname-len.
const usualNameLen = 102

// log logs the size of packets, and warns if there would be more room with a smaller -mtu.
func (s *payloadSizes) log(types []uint16, domain dns.Name) {
	mtu, usual := s.mtu(maxNameLen), s.mtu(usualNameLen)
	if usual == mtu {
		log.Infof("effective MTU %d", mtu)
	} else {
		log.Infof("effective MTU %d, and %d for clients with the default -max-qname-len", mtu, usual)
	}
	classic := func(nameLen int) int { return leastPayload(types, classicSize, nameLen, domain) - 2 }
	if maxUDPPayload > classicSize && classic(maxNameLen) >= minMTU && classic(usualNameLen) > usual {
		log.Warnf("there is more room for data with -mtu %d (%d bytes for clients with the default -max-qname-len) than with -mtu %d (%d)",
			classicSize, classic(usualNameLen), maxUDPPayload, usual)
	}
}

// minMTU is the smallest packet size for KCP that is of any use.
const minMTU = 80

// tooSmallError says what has to change when responses are too small.
func tooSmallError(rrType uint16, domain dns.Name) error {
	switch {
	case recordType == allTypes:
		return fmt.Errorf("-mtu must be at least %d, but is %d", leastMTU(rrType), maxUDPPayload)
	case !nameBased(rrType):
		return fmt.Errorf("-mtu must be at least %d with -record-type %s, but is %d", leastMTU(rrType), typeName(recordType), maxUDPPayload)
	}
	return fmt.Errorf("%s: the domain is too long for -record-type %s: it can have at most %d characters", domain, typeName(recordType), longestDomain(rrType))
}

// leastMTU returns the smallest -mtu for a type that has its data not in a name.
func leastMTU(rrType uint16) int {
	limit := 0
	for maxPayload(rrType, limit, maxNameLen, nil)-2 < minMTU {
		limit++
	}
	return limit
}

// longestDomain returns how many characters a domain can have at most for a type that has its data in
// a name below it, so that -mtu does not matter.
func longestDomain(rrType uint16) (characters int) {
	for maxPayload(rrType, 0, maxNameLen, nameOf(characters+1+2))-2 >= minMTU {
		characters++
	}
	return characters
}

// longDomain returns a warning if clients with the default settings cannot use the domain. They
// send names of at most 100 characters, which need room for the ClientID, a length byte and a
// packet of 25 bytes.
func longDomain(domain dns.Name, wireConfig turbotunnel.WireConfig) string {
	if wireConfig.IsDnstt() {
		return "" // its names are longer
	}
	octets := 0
	for _, label := range domain {
		octets += 1 + len(label)
	}
	// for the length bytes of the labels, and base32
	fits := func(octets, size int) bool {
		return (101-octets)*63/64*5/8 >= turbotunnel.WireConfig{ClientIDSize: size}.DataOverhead()+25
	}
	longest := func(size int) (characters int) {
		for fits(1+characters+1, size) {
			characters++
		}
		return characters
	}
	const small = 2 // clients use it if there is no room for more
	size := wireConfig.ClientIDSize
	if size <= 0 {
		size = small
	}
	if fits(octets, size) {
		return ""
	}
	warning := fmt.Sprintf("the domain is too long for clients with the default -max-qname-len: use one of at most %d characters", longest(size))
	switch {
	case size <= small:
	case fits(octets, small):
		warning += ", or leave out -clientid-size"
	default:
		warning += fmt.Sprintf(", or of %d without -clientid-size", longest(small))
	}
	return warning
}

func run(privkey []byte, domains *domains, upstream string, dnsConn net.PacketConn, dnsListener net.Listener, fallbackAddr *net.UDPAddr, idleTimeout time.Duration, keepAlive time.Duration, queueSize int, kcpWindowSize int, queueOverflowMode turbotunnel.QueueOverflowMode, wireConfig turbotunnel.WireConfig) error {
	defer dnsConn.Close()

	log.Infof("pubkey %x", noise.PubkeyFromPrivkey(privkey))

	// We have a variable amount of room in which to encode downstream
	// packets in each response, because each response must contain the
	// query's Question section, which is of variable length. But KCP cuts
	// data into packets before we know which query they answer. So a session
	// starts with packets that fit even in the worst case of a maximum-length
	// name. With a small -mtu, they get larger once we know the longest name that
	// its client sends, see payloadSizes. A client can use each of the domains, so
	// packets fit below the longest one. And they fit into the types that it uses.
	domains.current.Load().logSizes()
	if domains.file != "" {
		done, ended := make(chan struct{}), make(chan struct{})
		defer func() { close(done); <-ended }()
		go func() {
			defer close(ended)
			domains.watch(wireConfig, done)
		}()
	}

	// Start up the virtual PacketConn for turbotunnel.
	ttConn := turbotunnel.NewQueuePacketConn(turbotunnel.DummyAddr{}, idleTimeout*2, queueSize, queueOverflowMode)
	defer ttConn.Close() // nobody serves the sessions any more after this, so they end
	sessions := newSessionTable(idleTimeout)
	ln, err := kcp.ServeConn(nil, 0, 0, sessionPacketConn{ttConn, sessions})
	if err != nil {
		return fmt.Errorf("opening KCP listener: %v", err)
	}
	defer ln.Close()
	var tcp *tcpQueries
	if dnsListener != nil {
		tcp = newTCPQueries(dnsListener, maxTCPConns, tcpTimeout)
	}
	answers, paths, names := newRecentAnswers(), newClientPaths(tcp), newShortNames()
	served := servedForms()
	sessions.ended = paths.ended
	sessions.mtu = func(id turbotunnel.ClientID, namesAreKnown bool) (mtu, basis int) {
		nameLen := maxNameLen
		if namesAreKnown {
			nameLen, basis = paths.longestName(id), 1
		}
		groups := served
		if len(served) > 1 {
			var number int
			groups, number = paths.typesOf(id, time.Now())
			basis += 2 * number
		}
		return domains.mtu(groups, nameLen), basis
	}
	go func() {
		// Before the first data of a session is cut, its size becomes that for its client.
		err := acceptSessions(ln, sessions, privkey, domains.mtu(served, maxNameLen), upstream, keepAlive, kcpWindowSize)
		if err != nil {
			log.Warnf("accept sessions: %v", err)
		}
	}()

	ch := make(chan *record, 100)
	defer close(ch)

	// Create a fallback manager if an address is specified.
	var fallbackMgr *FallbackManager
	if fallbackAddr != nil {
		fallbackMgr = NewFallbackManager(dnsConn, fallbackAddr)
	}

	stats := &ServerStats{}
	done := make(chan struct{})
	defer close(done)
	go func() {
		ticker := time.NewTicker(5 * time.Second)
		defer ticker.Stop()
		for {
			select {
			case <-ticker.C:
				stats.log()
			case <-done:
				return
			}
		}
	}()

	if tcp != nil {
		tcpDone := make(chan struct{})
		defer func() { tcp.Close(); <-tcpDone }()
		go func() {
			defer close(tcpDone)
			survive.Loop(tcp, logPanic, func(tcp survive.Reader) error {
				return recvLoop(domains, tcp, ttConn, answers, paths, names, ch, nil, stats, wireConfig)
			})
		}()
	}

	go func() {
		err := sendLoops(dnsConn, paths, ttConn, sessions, ch)
		if err != nil {
			log.Warnf("sendLoop: %v", err)
		}
	}()

	process.Ready() // the ports are open, and all files are read
	return survive.Loop(dnsConn, logPanic, func(dnsConn survive.Reader) error {
		return recvLoop(domains, dnsConn, ttConn, answers, paths, names, ch, fallbackMgr, stats, wireConfig)
	})
}


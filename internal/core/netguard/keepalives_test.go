package netguard_test

import (
	"bufio"
	"context"
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/tls"
	"crypto/x509"
	"crypto/x509/pkix"
	"encoding/binary"
	"io"
	"math/big"
	"net"
	"net/http"
	"strconv"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"iworkflow/internal/core/netguard"
)

// http2Preface is the client connection preface of HTTP/2 (RFC 9113, section 3.4).
const http2Preface = "PRI * HTTP/2.0\r\n\r\nSM\r\n\r\n"

// Frame types and the REFUSED_STREAM error code of HTTP/2 (RFC 9113, sections 6 and 7).
const (
	frameHeaders     = 0x1
	frameRSTStream   = 0x3
	frameSettings    = 0x4
	errRefusedStream = 0x7
)

// refusingServer is a TLS server that refuses every HTTP/2 stream with RST_STREAM(REFUSED_STREAM), which the client
// retries on its own, and answers HTTP/1.1 clients with a 200. The standard library server cannot refuse a stream, so the
// frames are written here. requests counts the requests the server received.
type refusingServer struct {
	host     string
	port     int
	pool     *x509.CertPool
	requests atomic.Int32
}

// startRefusingServer serves on 127.0.0.1 with a certificate made in memory; the only trust is the pool of that certificate.
func startRefusingServer(t *testing.T) *refusingServer {
	t.Helper()
	key, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	require.NoError(t, err)
	template := &x509.Certificate{
		SerialNumber: big.NewInt(1),
		Subject:      pkix.Name{CommonName: "127.0.0.1"},
		NotBefore:    time.Now().Add(-time.Hour),
		NotAfter:     time.Now().Add(time.Hour),
		IPAddresses:  []net.IP{net.ParseIP("127.0.0.1")},
		KeyUsage:     x509.KeyUsageDigitalSignature,
		ExtKeyUsage:  []x509.ExtKeyUsage{x509.ExtKeyUsageServerAuth},
	}
	der, err := x509.CreateCertificate(rand.Reader, template, template, &key.PublicKey, key)
	require.NoError(t, err)
	leaf, err := x509.ParseCertificate(der)
	require.NoError(t, err)
	pool := x509.NewCertPool()
	pool.AddCert(leaf)

	inner, err := net.Listen("tcp", "127.0.0.1:0")
	require.NoError(t, err)
	addr := inner.Addr().(*net.TCPAddr)
	listener := tls.NewListener(inner, &tls.Config{
		Certificates: []tls.Certificate{{Certificate: [][]byte{der}, PrivateKey: key}},
		NextProtos:   []string{"h2", "http/1.1"},
	})

	srv := &refusingServer{host: "127.0.0.1", port: addr.Port, pool: pool}
	var (
		wg    sync.WaitGroup
		mu    sync.Mutex
		conns []net.Conn
	)
	wg.Add(1)
	go func() {
		defer wg.Done()
		for {
			conn, err := listener.Accept()
			if err != nil {
				return
			}
			mu.Lock()
			conns = append(conns, conn)
			mu.Unlock()
			wg.Add(1)
			go func() {
				defer wg.Done()
				srv.serve(conn)
			}()
		}
	}()
	t.Cleanup(func() {
		_ = listener.Close()
		mu.Lock()
		for _, conn := range conns {
			_ = conn.Close()
		}
		mu.Unlock()
		wg.Wait()
	})
	return srv
}

func (s *refusingServer) serve(conn net.Conn) {
	tlsConn, ok := conn.(*tls.Conn)
	if !ok || tlsConn.Handshake() != nil {
		return
	}
	reader := bufio.NewReader(conn)
	if tlsConn.ConnectionState().NegotiatedProtocol == "h2" {
		s.serveHTTP2(conn, reader)
		return
	}
	s.serveHTTP1(conn, reader)
}

func (s *refusingServer) serveHTTP2(conn net.Conn, reader *bufio.Reader) {
	preface := make([]byte, len(http2Preface))
	if _, err := io.ReadFull(reader, preface); err != nil || string(preface) != http2Preface {
		return
	}
	if _, err := conn.Write(frame(frameSettings, 0, 0, nil)); err != nil {
		return
	}
	header := make([]byte, 9)
	for {
		if _, err := io.ReadFull(reader, header); err != nil {
			return
		}
		length := int64(header[0])<<16 | int64(header[1])<<8 | int64(header[2])
		streamID := binary.BigEndian.Uint32(header[5:9]) & 0x7fffffff
		if _, err := io.CopyN(io.Discard, reader, length); err != nil {
			return
		}
		if header[3] != frameHeaders {
			continue
		}
		s.requests.Add(1)
		refused := make([]byte, 4)
		binary.BigEndian.PutUint32(refused, errRefusedStream)
		if _, err := conn.Write(frame(frameRSTStream, 0, streamID, refused)); err != nil {
			return
		}
	}
}

func (s *refusingServer) serveHTTP1(conn net.Conn, reader *bufio.Reader) {
	for {
		line, err := reader.ReadString('\n')
		if err != nil {
			return
		}
		if line == "\r\n" || line == "\n" {
			break
		}
	}
	s.requests.Add(1)
	_, _ = io.WriteString(conn, "HTTP/1.1 200 OK\r\nContent-Length: 2\r\nConnection: close\r\n\r\nok")
}

// frame encodes one HTTP/2 frame: the 9-byte header and the payload.
func frame(typ byte, flags byte, streamID uint32, payload []byte) []byte {
	out := make([]byte, 9+len(payload))
	out[0] = byte(len(payload) >> 16)
	out[1] = byte(len(payload) >> 8)
	out[2] = byte(len(payload))
	out[3] = typ
	out[4] = flags
	binary.BigEndian.PutUint32(out[5:9], streamID)
	copy(out[9:], payload)
	return out
}

// Without keep-alives, the bots' web tools send one request per call. A refused HTTP/2 stream makes the client send the
// request again on its own, so the transport must stay on HTTP/1.1 (see WithoutKeepAlives).
func TestWithoutKeepAlivesSendsOneRequestPerCall(t *testing.T) {
	t.Parallel()
	srv := startRefusingServer(t)
	transport := netguard.NewTransport(
		netguard.Policy{Pinned: []netguard.Allow{{Host: srv.host, Port: srv.port}}},
		netguard.WithoutKeepAlives(),
	)
	transport.TLSClientConfig = &tls.Config{RootCAs: srv.pool}
	t.Cleanup(transport.CloseIdleConnections)
	client := &http.Client{Transport: transport}
	target := "https://" + net.JoinHostPort(srv.host, strconv.Itoa(srv.port)) + "/"

	for call := 1; call <= 2; call++ {
		before := srv.requests.Load()
		ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
		req, err := http.NewRequestWithContext(ctx, http.MethodGet, target, nil)
		require.NoError(t, err)
		resp, err := client.Do(req)
		cancel()
		if assert.NoError(t, err, "call %d", call) {
			assert.Equal(t, http.StatusOK, resp.StatusCode, "call %d", call)
			assert.Equal(t, 1, resp.ProtoMajor, "call %d: HTTP/1.1 expected", call)
			require.NoError(t, resp.Body.Close())
		}
		assert.Equal(t, int32(1), srv.requests.Load()-before, "call %d: requests the server received", call)
	}
}

// Without WithoutKeepAlives the transport keeps HTTP/2 on, as before; only the keep-alive-free clients change.
func TestDefaultTransportKeepsHTTP2(t *testing.T) {
	t.Parallel()
	transport := netguard.NewTransport(netguard.Policy{})
	assert.True(t, transport.ForceAttemptHTTP2)
	assert.Nil(t, transport.TLSNextProto)
	assert.False(t, transport.DisableKeepAlives)
}

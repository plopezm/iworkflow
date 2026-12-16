package relayproto

import (
	"crypto/subtle"
	"crypto/tls"
	"crypto/x509"
	"errors"
	"fmt"
	"net/http"
)

// ErrFingerprintMismatch reports a peer whose certificate is not the one that was pinned.
var ErrFingerprintMismatch error = errors.New("peer certificate does not match the pinned fingerprint")

// ErrNotHTTP2 reports a peer that did not negotiate HTTP/2, which the relay channels require.
var ErrNotHTTP2 error = errors.New("peer did not negotiate HTTP/2")

// pinned returns a verifier that accepts only a leaf certificate with the expected fingerprint. Trust comes from
// the pin, not from a certificate authority, so chains are never validated.
func pinned(fingerprint string) func([][]byte, [][]*x509.Certificate) error {
	return func(rawCerts [][]byte, _ [][]*x509.Certificate) error {
		if len(rawCerts) == 0 {
			return fmt.Errorf("no peer certificate: %w", ErrFingerprintMismatch)
		}
		got := FingerprintOf(rawCerts[0])
		if subtle.ConstantTimeCompare([]byte(got), []byte(fingerprint)) != 1 {
			return ErrFingerprintMismatch
		}
		return nil
	}
}

// ServerTLS is the TLS configuration of a node: it speaks h2, requires a client certificate and accepts only the
// master whose fingerprint was configured.
func ServerTLS(node Identity, masterFingerprint string) *tls.Config {
	return &tls.Config{
		Certificates:          []tls.Certificate{node.Cert},
		MinVersion:            tls.VersionTLS13,
		NextProtos:            []string{"h2"},
		ClientAuth:            tls.RequireAnyClientCert,
		VerifyPeerCertificate: pinned(masterFingerprint),
	}
}

// ClientTLS is the TLS configuration of the master towards one node: it presents its own certificate and accepts
// only the node certificate that was pinned when the node was added.
func ClientTLS(master Identity, nodeFingerprint string) *tls.Config {
	config := &tls.Config{
		MinVersion: tls.VersionTLS13,
		NextProtos: []string{"h2"},
		// The pin below replaces the CA validation; skipping it here is what makes self-signed nodes usable.
		InsecureSkipVerify:    true, //nolint:gosec // peer is authenticated by VerifyPeerCertificate
		VerifyPeerCertificate: pinned(nodeFingerprint),
	}
	if len(master.Cert.Certificate) > 0 {
		config.Certificates = []tls.Certificate{master.Cert}
	}
	return config
}

// NewClient returns an HTTP client bound to one node: HTTP/2 only, mutual TLS and the node fingerprint pinned.
func NewClient(master Identity, nodeFingerprint string) *http.Client {
	return &http.Client{Transport: &http.Transport{
		TLSClientConfig:   ClientTLS(master, nodeFingerprint),
		ForceAttemptHTTP2: true,
	}}
}

// Package relayproto is the transport shared by the iworkflow master and the irelay nodes: certificate identities
// pinned by fingerprint, mutual TLS over HTTP/2 and the versioned handshake. It knows nothing about modules.
package relayproto

import (
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/sha256"
	"crypto/tls"
	"crypto/x509"
	"crypto/x509/pkix"
	"encoding/hex"
	"encoding/pem"
	"fmt"
	"math/big"
	"os"
	"path/filepath"
	"time"
)

const (
	certFile      string        = "relay-cert.pem"
	keyFile       string        = "relay-key.pem"
	validity      time.Duration = 825 * 24 * time.Hour
	renewBefore   time.Duration = 30 * 24 * time.Hour
	dirMode       os.FileMode   = 0o700
	privateMode   os.FileMode   = 0o600
	serialBitSize uint          = 128
)

// Identity is the certificate a peer presents, both as TLS server and as TLS client, and its pinned fingerprint.
type Identity struct {
	Name        string
	Cert        tls.Certificate
	Fingerprint string
}

// FingerprintOf returns the lowercase hex SHA-256 of a DER certificate; peers pin each other by this value.
func FingerprintOf(der []byte) string {
	sum := sha256.Sum256(der)
	return hex.EncodeToString(sum[:])
}

// NewIdentity creates an in-memory self-signed identity valid for both server and client authentication.
func NewIdentity(name string, now time.Time) (Identity, error) {
	certPEM, keyPEM, err := generate(name, now)
	if err != nil {
		return Identity{}, err
	}
	return fromPEM(name, certPEM, keyPEM)
}

// LoadOrCreateIdentity reuses the identity saved in dir and creates it when it is missing, unreadable or about to
// expire, so the fingerprint a peer pinned stays stable between restarts.
func LoadOrCreateIdentity(dir string, name string, now time.Time) (Identity, error) {
	certPath, keyPath := filepath.Join(dir, certFile), filepath.Join(dir, keyFile)
	if id, ok := loadUsable(certPath, keyPath, name, now); ok {
		return id, nil
	}
	certPEM, keyPEM, err := generate(name, now)
	if err != nil {
		return Identity{}, err
	}
	if err := os.MkdirAll(dir, dirMode); err != nil {
		return Identity{}, fmt.Errorf("create the relay identity folder: %w", err)
	}
	if err := os.WriteFile(keyPath, keyPEM, privateMode); err != nil {
		return Identity{}, fmt.Errorf("write the relay key: %w", err)
	}
	if err := os.WriteFile(certPath, certPEM, privateMode); err != nil {
		return Identity{}, fmt.Errorf("write the relay certificate: %w", err)
	}
	return fromPEM(name, certPEM, keyPEM)
}

func loadUsable(certPath string, keyPath string, name string, now time.Time) (Identity, bool) {
	certPEM, err := os.ReadFile(certPath)
	if err != nil {
		return Identity{}, false
	}
	keyPEM, err := os.ReadFile(keyPath)
	if err != nil {
		return Identity{}, false
	}
	id, err := fromPEM(name, certPEM, keyPEM)
	if err != nil {
		return Identity{}, false
	}
	leaf, err := x509.ParseCertificate(id.Cert.Certificate[0])
	if err != nil || now.Add(renewBefore).After(leaf.NotAfter) {
		return Identity{}, false
	}
	return id, true
}

func fromPEM(name string, certPEM []byte, keyPEM []byte) (Identity, error) {
	pair, err := tls.X509KeyPair(certPEM, keyPEM)
	if err != nil {
		return Identity{}, fmt.Errorf("load the relay identity: %w", err)
	}
	return Identity{Name: name, Cert: pair, Fingerprint: FingerprintOf(pair.Certificate[0])}, nil
}

func generate(name string, now time.Time) ([]byte, []byte, error) {
	priv, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	if err != nil {
		return nil, nil, fmt.Errorf("generate the relay key: %w", err)
	}
	serial, err := rand.Int(rand.Reader, new(big.Int).Lsh(big.NewInt(1), serialBitSize))
	if err != nil {
		return nil, nil, fmt.Errorf("generate the relay certificate serial: %w", err)
	}
	template := &x509.Certificate{
		SerialNumber: serial,
		Subject:      pkix.Name{CommonName: name},
		NotBefore:    now.Add(-time.Hour),
		NotAfter:     now.Add(validity),
		KeyUsage:     x509.KeyUsageDigitalSignature,
		ExtKeyUsage:  []x509.ExtKeyUsage{x509.ExtKeyUsageServerAuth, x509.ExtKeyUsageClientAuth},
	}
	der, err := x509.CreateCertificate(rand.Reader, template, template, &priv.PublicKey, priv)
	if err != nil {
		return nil, nil, fmt.Errorf("sign the relay certificate: %w", err)
	}
	keyDER, err := x509.MarshalECPrivateKey(priv)
	if err != nil {
		return nil, nil, fmt.Errorf("encode the relay key: %w", err)
	}
	return pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: der}),
		pem.EncodeToMemory(&pem.Block{Type: "EC PRIVATE KEY", Bytes: keyDER}), nil
}

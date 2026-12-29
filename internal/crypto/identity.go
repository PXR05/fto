package crypto

import (
	"crypto/ed25519"
	"crypto/rand"
	"crypto/sha256"
	"crypto/subtle"
	"crypto/tls"
	"crypto/x509"
	"crypto/x509/pkix"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"math/big"
	"os"
	"path/filepath"
	"sync"
	"time"
)

const (
	ALPNProtocol     = "fto/1"
	ALPNTrustControl = "fto-trust/1"
	FingerprintSize  = 16
)

var (
	ErrMissingPeerCertificate = errors.New("peer did not present a TLS certificate")
	ErrFingerprintMismatch    = errors.New("peer certificate fingerprint mismatch")
)

type Identity struct {
	Certificate  tls.Certificate
	Fingerprint  [FingerprintSize]byte
	PublicKey    ed25519.PublicKey
	PrivateKey   ed25519.PrivateKey
	cacheOnce    sync.Once
	sessionCache tls.ClientSessionCache
	ticketOnce   sync.Once
	ticketKey    [32]byte
}

func (id *Identity) clientSessionCache() tls.ClientSessionCache {
	id.cacheOnce.Do(func() {
		id.sessionCache = tls.NewLRUClientSessionCache(64)
	})
	return id.sessionCache
}

func (id *Identity) serverTicketKey() [32]byte {
	id.ticketOnce.Do(func() {
		h := sha256.New()
		h.Write([]byte("fto-ticket-v1|"))
		h.Write(id.PrivateKey)
		copy(id.ticketKey[:], h.Sum(nil))
	})
	return id.ticketKey
}

type persistedIdentity struct {
	PrivateKey string `json:"private_key"`
	CertDER    string `json:"cert_der"`
}

func NewIdentity() (*Identity, error) {
	return newIdentityWithDuration("fto-ephemeral", 24*time.Hour)
}

func newIdentityWithDuration(commonName string, validFor time.Duration) (*Identity, error) {
	pub, priv, err := ed25519.GenerateKey(rand.Reader)
	if err != nil {
		return nil, fmt.Errorf("generate ed25519 key: %w", err)
	}

	serialLimit := new(big.Int).Lsh(big.NewInt(1), 128)
	serial, err := rand.Int(rand.Reader, serialLimit)
	if err != nil {
		return nil, fmt.Errorf("generate serial number: %w", err)
	}

	now := time.Now()
	tmpl := &x509.Certificate{
		SerialNumber:          serial,
		Subject:               pkix.Name{CommonName: commonName},
		NotBefore:             now.Add(-5 * time.Minute),
		NotAfter:              now.Add(validFor),
		KeyUsage:              x509.KeyUsageDigitalSignature,
		ExtKeyUsage:           []x509.ExtKeyUsage{x509.ExtKeyUsageServerAuth, x509.ExtKeyUsageClientAuth},
		BasicConstraintsValid: true,
	}

	der, err := x509.CreateCertificate(rand.Reader, tmpl, tmpl, pub, priv)
	if err != nil {
		return nil, fmt.Errorf("create self-signed certificate: %w", err)
	}

	return &Identity{
		Certificate: tls.Certificate{
			Certificate: [][]byte{der},
			PrivateKey:  priv,
		},
		Fingerprint: CertFingerprint(der),
		PublicKey:   pub,
		PrivateKey:  priv,
	}, nil
}

func LoadOrCreateIdentity(path string) (*Identity, error) {
	data, err := os.ReadFile(path)
	if err == nil {
		var saved persistedIdentity
		if err := json.Unmarshal(data, &saved); err != nil {
			return nil, fmt.Errorf("parse identity file: %w", err)
		}
		privBytes, err := base64.RawURLEncoding.DecodeString(saved.PrivateKey)
		if err != nil || len(privBytes) != ed25519.PrivateKeySize {
			return nil, fmt.Errorf("invalid private key in identity file")
		}
		der, err := base64.RawURLEncoding.DecodeString(saved.CertDER)
		if err != nil || len(der) == 0 {
			return nil, fmt.Errorf("invalid certificate in identity file")
		}
		priv := ed25519.PrivateKey(privBytes)
		pub := priv.Public().(ed25519.PublicKey)
		if _, err := x509.ParseCertificate(der); err != nil {
			return nil, fmt.Errorf("parse certificate in identity file: %w", err)
		}
		return &Identity{
			Certificate: tls.Certificate{
				Certificate: [][]byte{der},
				PrivateKey:  priv,
			},
			Fingerprint: CertFingerprint(der),
			PublicKey:   pub,
			PrivateKey:  priv,
		}, nil
	}
	if !errors.Is(err, os.ErrNotExist) {
		return nil, fmt.Errorf("read identity file: %w", err)
	}

	id, err := newIdentityWithDuration("fto-node", 10*365*24*time.Hour)
	if err != nil {
		return nil, err
	}
	dir := filepath.Dir(path)
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return nil, fmt.Errorf("create identity dir: %w", err)
	}
	saved := persistedIdentity{
		PrivateKey: base64.RawURLEncoding.EncodeToString(id.PrivateKey),
		CertDER:    base64.RawURLEncoding.EncodeToString(id.Certificate.Certificate[0]),
	}
	raw, err := json.MarshalIndent(saved, "", "  ")
	if err != nil {
		return nil, err
	}
	raw = append(raw, '\n')
	tmp, err := os.CreateTemp(dir, "identity-*.tmp")
	if err != nil {
		return nil, err
	}
	tmpPath := tmp.Name()
	if _, err := tmp.Write(raw); err != nil {
		_ = tmp.Close()
		_ = os.Remove(tmpPath)
		return nil, err
	}
	if err := tmp.Close(); err != nil {
		_ = os.Remove(tmpPath)
		return nil, err
	}
	_ = os.Chmod(tmpPath, 0o600)
	if err := os.Rename(tmpPath, path); err != nil {
		_ = os.Remove(tmpPath)
		return nil, err
	}
	return id, nil
}

func CertFingerprint(rawCert []byte) [FingerprintSize]byte {
	sum := sha256.Sum256(rawCert)
	var fp [FingerprintSize]byte
	copy(fp[:], sum[:FingerprintSize])
	return fp
}

func CertFingerprintBase64(rawCert []byte) string {
	fp := CertFingerprint(rawCert)
	return base64.RawURLEncoding.EncodeToString(fp[:])
}

func (id *Identity) FingerprintBase64() string {
	return base64.RawURLEncoding.EncodeToString(id.Fingerprint[:])
}

func (id *Identity) PeerID() string {
	return id.FingerprintBase64()
}

func (id *Identity) ShortID() string {
	pid := id.PeerID()
	if len(pid) >= 8 {
		return pid[:4] + "-" + pid[4:8]
	}
	return pid
}

func (id *Identity) PublicKeyBase64() string {
	return base64.RawURLEncoding.EncodeToString(id.PublicKey)
}

func (id *Identity) Sign(msg []byte) []byte {
	return ed25519.Sign(id.PrivateKey, msg)
}

func VerifySignature(pub ed25519.PublicKey, msg, sig []byte) bool {
	if len(pub) != ed25519.PublicKeySize || len(sig) != ed25519.SignatureSize {
		return false
	}
	return ed25519.Verify(pub, msg, sig)
}

func DecodeFingerprint(s string) ([]byte, error) {
	b, err := base64.RawURLEncoding.DecodeString(s)
	if err != nil {
		return nil, fmt.Errorf("decode fingerprint: %w", err)
	}
	if len(b) != FingerprintSize {
		return nil, fmt.Errorf("invalid fingerprint length %d (want %d)", len(b), FingerprintSize)
	}
	return b, nil
}

func GenerateToken() (string, error) {
	b := make([]byte, 8)
	if _, err := rand.Read(b); err != nil {
		return "", fmt.Errorf("generate token: %w", err)
	}
	return base64.RawURLEncoding.EncodeToString(b), nil
}

func (id *Identity) ServerTLSConfig(expectedPeerFP []byte) *tls.Config {
	cfg := &tls.Config{
		Certificates: []tls.Certificate{id.Certificate},
		MinVersion:   tls.VersionTLS13,
		NextProtos:   []string{ALPNProtocol},
	}
	if len(expectedPeerFP) > 0 {
		pinned := make([]byte, len(expectedPeerFP))
		copy(pinned, expectedPeerFP)
		cfg.ClientAuth = tls.RequireAnyClientCert
		cfg.VerifyPeerCertificate = verifyFingerprintFunc(pinned)
	}
	return cfg
}

func (id *Identity) ServerTLSConfigAnyClient() *tls.Config {
	cfg := &tls.Config{
		Certificates: []tls.Certificate{id.Certificate},
		MinVersion:   tls.VersionTLS13,
		NextProtos:   []string{ALPNProtocol, ALPNTrustControl},
		ClientAuth:   tls.RequireAnyClientCert,
	}
	cfg.SetSessionTicketKeys([][32]byte{id.serverTicketKey()})
	return cfg
}

func (id *Identity) ClientTrustTLSConfig(expectedPeerFP []byte) (*tls.Config, error) {
	cfg, err := id.ClientTLSConfig(expectedPeerFP)
	if err != nil {
		return nil, err
	}
	cfg.NextProtos = []string{ALPNTrustControl}
	cfg.ClientSessionCache = nil
	return cfg, nil
}

func (id *Identity) ClientTLSConfig(expectedPeerFP []byte) (*tls.Config, error) {
	if len(expectedPeerFP) != FingerprintSize {
		return nil, fmt.Errorf("expected peer fingerprint must be %d bytes, got %d", FingerprintSize, len(expectedPeerFP))
	}
	pinned := make([]byte, len(expectedPeerFP))
	copy(pinned, expectedPeerFP)
	return &tls.Config{
		Certificates:          []tls.Certificate{id.Certificate},
		MinVersion:            tls.VersionTLS13,
		NextProtos:            []string{ALPNProtocol},
		ServerName:            base64.RawURLEncoding.EncodeToString(pinned) + ".fto.local",
		ClientSessionCache:    id.clientSessionCache(),
		InsecureSkipVerify:    true,
		VerifyPeerCertificate: verifyFingerprintFunc(pinned),
	}, nil
}

func verifyFingerprintFunc(expected []byte) func(rawCerts [][]byte, _ [][]*x509.Certificate) error {
	return func(rawCerts [][]byte, _ [][]*x509.Certificate) error {
		if len(rawCerts) == 0 {
			return ErrMissingPeerCertificate
		}
		sum := sha256.Sum256(rawCerts[0])
		if subtle.ConstantTimeCompare(sum[:FingerprintSize], expected) != 1 {
			return ErrFingerprintMismatch
		}
		return nil
	}
}

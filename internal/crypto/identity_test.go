package crypto

import (
	"crypto/tls"
	"errors"
	"io"
	"net"
	"path/filepath"
	"testing"
)

func tcpPair(t *testing.T) (net.Conn, net.Conn) {
	t.Helper()
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatalf("listen: %v", err)
	}
	defer ln.Close()
	ch := make(chan net.Conn, 1)
	go func() {
		c, _ := ln.Accept()
		ch <- c
	}()
	c2, err := net.Dial("tcp", ln.Addr().String())
	if err != nil {
		t.Fatalf("dial: %v", err)
	}
	c1 := <-ch
	if c1 == nil {
		t.Fatalf("accept failed")
	}
	return c1, c2
}

func TestIdentityMutualTLSHandshake(t *testing.T) {
	serverID, err := NewIdentity()
	if err != nil {
		t.Fatalf("NewIdentity server: %v", err)
	}
	clientID, err := NewIdentity()
	if err != nil {
		t.Fatalf("NewIdentity client: %v", err)
	}

	c1, c2 := tcpPair(t)
	defer c1.Close()
	defer c2.Close()

	srvTLS := tls.Server(c1, serverID.ServerTLSConfig(clientID.Fingerprint[:]))
	cliCfg, err := clientID.ClientTLSConfig(serverID.Fingerprint[:])
	if err != nil {
		t.Fatalf("ClientTLSConfig: %v", err)
	}
	cliTLS := tls.Client(c2, cliCfg)

	errCh := make(chan error, 1)
	go func() {
		if err := srvTLS.Handshake(); err != nil {
			errCh <- err
			return
		}
		buf := make([]byte, 4)
		_, err := io.ReadFull(srvTLS, buf)
		if err != nil {
			errCh <- err
			return
		}
		_, err = srvTLS.Write(buf)
		errCh <- err
	}()

	if err := cliTLS.Handshake(); err != nil {
		t.Fatalf("client handshake: %v", err)
	}
	writeErrCh := make(chan error, 1)
	go func() {
		_, werr := cliTLS.Write([]byte("ping"))
		writeErrCh <- werr
	}()
	resp := make([]byte, 4)
	if _, err := io.ReadFull(cliTLS, resp); err != nil {
		t.Fatalf("client read: %v", err)
	}
	if string(resp) != "ping" {
		t.Fatalf("got %q, want ping", resp)
	}
	if err := <-writeErrCh; err != nil {
		t.Fatalf("client write: %v", err)
	}
	if err := <-errCh; err != nil {
		t.Fatalf("server err: %v", err)
	}
}

func TestIdentityRejectsMismatchedFingerprint(t *testing.T) {
	serverID, err := NewIdentity()
	if err != nil {
		t.Fatalf("NewIdentity server: %v", err)
	}
	clientID, err := NewIdentity()
	if err != nil {
		t.Fatalf("NewIdentity client: %v", err)
	}
	wrongID, err := NewIdentity()
	if err != nil {
		t.Fatalf("NewIdentity wrong: %v", err)
	}

	c1, c2 := tcpPair(t)
	defer c1.Close()
	defer c2.Close()

	srvTLS := tls.Server(c1, serverID.ServerTLSConfig(nil))
	cliCfg, err := clientID.ClientTLSConfig(wrongID.Fingerprint[:])
	if err != nil {
		t.Fatalf("ClientTLSConfig: %v", err)
	}
	cliTLS := tls.Client(c2, cliCfg)

	go func() {
		_ = srvTLS.Handshake()
	}()

	err = cliTLS.Handshake()
	if !errors.Is(err, ErrFingerprintMismatch) {
		t.Fatalf("expected ErrFingerprintMismatch, got %v", err)
	}
}

func TestDecodeFingerprintRoundTrip(t *testing.T) {
	id, err := NewIdentity()
	if err != nil {
		t.Fatalf("NewIdentity: %v", err)
	}
	b64 := id.FingerprintBase64()
	decoded, err := DecodeFingerprint(b64)
	if err != nil {
		t.Fatalf("DecodeFingerprint: %v", err)
	}
	if string(decoded) != string(id.Fingerprint[:]) {
		t.Fatalf("fingerprint mismatch after round-trip")
	}
	if _, err := DecodeFingerprint("bad"); err == nil {
		t.Fatal("expected error for invalid fingerprint")
	}
}

func TestLoadOrCreateIdentityPersistenceAndSigning(t *testing.T) {
	path := filepath.Join(t.TempDir(), "nested", "identity.key")

	id1, err := LoadOrCreateIdentity(path)
	if err != nil {
		t.Fatalf("first LoadOrCreateIdentity: %v", err)
	}
	id2, err := LoadOrCreateIdentity(path)
	if err != nil {
		t.Fatalf("second LoadOrCreateIdentity: %v", err)
	}
	if id1.PeerID() != id2.PeerID() {
		t.Fatalf("PeerID changed across reload: %s vs %s", id1.PeerID(), id2.PeerID())
	}
	if id1.ShortID() == "" || len(id1.ShortID()) != 9 {
		t.Fatalf("unexpected ShortID: %q", id1.ShortID())
	}

	msg := []byte("fto-presence-test")
	sig := id1.Sign(msg)
	if !VerifySignature(id2.PublicKey, msg, sig) {
		t.Fatal("expected signature to verify with reloaded public key")
	}
	if VerifySignature(id2.PublicKey, []byte("tampered"), sig) {
		t.Fatal("expected tampered message to fail verification")
	}

	c1, c2 := tcpPair(t)
	defer c1.Close()
	defer c2.Close()

	srvTLS := tls.Server(c1, id1.ServerTLSConfigAnyClient())
	cliCfg, err := id2.ClientTLSConfig(id1.Fingerprint[:])
	if err != nil {
		t.Fatalf("ClientTLSConfig: %v", err)
	}
	cliTLS := tls.Client(c2, cliCfg)

	errCh := make(chan error, 1)
	go func() {
		errCh <- srvTLS.Handshake()
	}()
	if err := cliTLS.Handshake(); err != nil {
		t.Fatalf("client handshake: %v", err)
	}
	if err := <-errCh; err != nil {
		t.Fatalf("server handshake: %v", err)
	}
	certs := srvTLS.ConnectionState().PeerCertificates
	if len(certs) == 0 {
		t.Fatal("expected server to receive client peer certificate")
	}
	if got := CertFingerprintBase64(certs[0].Raw); got != id2.FingerprintBase64() {
		t.Fatalf("got peer fingerprint %s, want %s", got, id2.FingerprintBase64())
	}
}

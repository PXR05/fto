package crypto

import (
	"crypto/tls"
	"errors"
	"io"
	"net"
	"testing"
)

func TestIdentityMutualTLSHandshake(t *testing.T) {
	serverID, err := NewIdentity()
	if err != nil {
		t.Fatalf("NewIdentity server: %v", err)
	}
	clientID, err := NewIdentity()
	if err != nil {
		t.Fatalf("NewIdentity client: %v", err)
	}

	c1, c2 := net.Pipe()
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
	if _, err := cliTLS.Write([]byte("ping")); err != nil {
		t.Fatalf("client write: %v", err)
	}
	resp := make([]byte, 4)
	if _, err := io.ReadFull(cliTLS, resp); err != nil {
		t.Fatalf("client read: %v", err)
	}
	if string(resp) != "ping" {
		t.Fatalf("got %q, want ping", resp)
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

	c1, c2 := net.Pipe()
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

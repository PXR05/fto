package transfer

import (
	"crypto/aes"
	"crypto/cipher"
	"crypto/rand"
	"encoding/base64"
	"encoding/binary"
	"errors"
	"fmt"
)

const (
	WebFrameMeta     byte = 0x01
	WebFrameAccept   byte = 0x02
	WebFrameChunk    byte = 0x03
	WebFrameFileDone byte = 0x04
	WebFrameComplete byte = 0x05
	WebFrameError    byte = 0x06

	WebFrameHeaderSize = 9
	WebKeySize         = 32
)

var (
	WebDirSenderToBrowser = [4]byte{'S', '2', 'B', 0}
	WebDirBrowserToSender = [4]byte{'B', '2', 'S', 0}
)

func GenerateWebShareKey() ([]byte, string, error) {
	key := make([]byte, WebKeySize)
	if _, err := rand.Read(key); err != nil {
		return nil, "", fmt.Errorf("generate web share key: %w", err)
	}
	return key, base64.RawURLEncoding.EncodeToString(key), nil
}

func makeWebNonce(dir [4]byte, seq uint64) [12]byte {
	var nonce [12]byte
	copy(nonce[0:4], dir[:])
	binary.BigEndian.PutUint64(nonce[4:12], seq)
	return nonce
}

func EncryptWebFrame(key []byte, dir [4]byte, seq uint64, frameType byte, plaintext []byte) ([]byte, error) {
	if len(key) != WebKeySize {
		return nil, fmt.Errorf("invalid key length %d (want %d)", len(key), WebKeySize)
	}
	block, err := aes.NewCipher(key)
	if err != nil {
		return nil, err
	}
	aead, err := cipher.NewGCM(block)
	if err != nil {
		return nil, err
	}
	header := make([]byte, WebFrameHeaderSize)
	header[0] = frameType
	binary.BigEndian.PutUint64(header[1:9], seq)
	nonce := makeWebNonce(dir, seq)
	return aead.Seal(header, nonce[:], plaintext, header), nil
}

func DecryptWebFrame(key []byte, dir [4]byte, frame []byte) (byte, uint64, []byte, error) {
	if len(key) != WebKeySize {
		return 0, 0, nil, fmt.Errorf("invalid key length %d (want %d)", len(key), WebKeySize)
	}
	if len(frame) < WebFrameHeaderSize+16 {
		return 0, 0, nil, errors.New("frame too short")
	}
	header := frame[:WebFrameHeaderSize]
	frameType := header[0]
	seq := binary.BigEndian.Uint64(header[1:9])
	block, err := aes.NewCipher(key)
	if err != nil {
		return 0, 0, nil, err
	}
	aead, err := cipher.NewGCM(block)
	if err != nil {
		return 0, 0, nil, err
	}
	nonce := makeWebNonce(dir, seq)
	plaintext, err := aead.Open(nil, nonce[:], frame[WebFrameHeaderSize:], header)
	if err != nil {
		return 0, 0, nil, err
	}
	return frameType, seq, plaintext, nil
}

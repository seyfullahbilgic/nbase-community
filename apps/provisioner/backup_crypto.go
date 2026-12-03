package main

import (
	"bufio"
	"bytes"
	"crypto/aes"
	"crypto/cipher"
	"crypto/hmac"
	"crypto/rand"
	"crypto/sha256"
	"encoding/binary"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
)

const backupMagic = "NBASEBACKUP1\x00"
const backupChunk = 64 * 1024

func backupCurrentKey() ([]byte, string, error) {
	b, e := hex.DecodeString(os.Getenv("NBASE_BACKUP_KEY"))
	if e != nil || len(b) != 32 {
		return nil, "", errors.New("NBASE_BACKUP_KEY must contain 64 hex characters")
	}
	h := sha256.Sum256(b)
	return b, hex.EncodeToString(h[:8]), nil
}
func backupReadKey(id string) ([]byte, error) {
	current, kid, e := backupCurrentKey()
	if e == nil && kid == id {
		return current, nil
	}
	var previous []string
	if raw := os.Getenv("NBASE_BACKUP_PREVIOUS_KEYS"); raw != "" {
		if json.Unmarshal([]byte(raw), &previous) != nil || len(previous) > 8 {
			return nil, errors.New("invalid backup key ring")
		}
	}
	for _, encoded := range previous {
		b, e := hex.DecodeString(encoded)
		if e != nil || len(b) != 32 {
			continue
		}
		sum := sha256.Sum256(b)
		if hex.EncodeToString(sum[:8]) == id {
			return b, nil
		}
	}
	return nil, errors.New("backup decryption key unavailable")
}
func backupCipher(key []byte, aad string) (cipher.AEAD, error) {
	kdf := hmac.New(sha256.New, key)
	kdf.Write([]byte("nbase-backup-component:" + aad))
	block, e := aes.NewCipher(kdf.Sum(nil))
	if e != nil {
		return nil, e
	}
	return cipher.NewGCM(block)
}

type backupEncryptWriter struct {
	out     io.Writer
	aead    cipher.AEAD
	prefix  [8]byte
	counter uint32
	aad     string
	pending []byte
	closed  bool
}

func newBackupEncryptWriter(out io.Writer, key []byte, aad string) (*backupEncryptWriter, error) {
	a, e := backupCipher(key, aad)
	if e != nil {
		return nil, e
	}
	w := &backupEncryptWriter{out: out, aead: a, aad: aad}
	if _, e = rand.Read(w.prefix[:]); e != nil {
		return nil, e
	}
	if _, e = io.WriteString(out, backupMagic); e != nil {
		return nil, e
	}
	if _, e = out.Write(w.prefix[:]); e != nil {
		return nil, e
	}
	return w, nil
}
func (w *backupEncryptWriter) frame(data []byte) error {
	if w.counter == ^uint32(0) {
		return errors.New("backup component too large")
	}
	nonce := make([]byte, 12)
	copy(nonce, w.prefix[:])
	binary.BigEndian.PutUint32(nonce[8:], w.counter)
	additional := append([]byte(w.aad), nonce[8:]...)
	encrypted := w.aead.Seal(nil, nonce, data, additional)
	var length [4]byte
	binary.BigEndian.PutUint32(length[:], uint32(len(encrypted)))
	if _, e := w.out.Write(length[:]); e != nil {
		return e
	}
	if _, e := w.out.Write(encrypted); e != nil {
		return e
	}
	w.counter++
	return nil
}
func (w *backupEncryptWriter) Write(p []byte) (int, error) {
	if w.closed {
		return 0, errors.New("backup writer closed")
	}
	written := 0
	for len(p) > 0 {
		space := backupChunk - len(w.pending)
		n := len(p)
		if n > space {
			n = space
		}
		w.pending = append(w.pending, p[:n]...)
		p = p[n:]
		written += n
		if len(w.pending) == backupChunk {
			if e := w.frame(w.pending); e != nil {
				return written, e
			}
			w.pending = w.pending[:0]
		}
	}
	return written, nil
}
func (w *backupEncryptWriter) Close() error {
	if w.closed {
		return errors.New("backup writer closed")
	}
	w.closed = true
	if len(w.pending) > 0 {
		if e := w.frame(w.pending); e != nil {
			return e
		}
	}
	return w.frame(nil)
}

type backupDecryptReader struct {
	in      *bufio.Reader
	aead    cipher.AEAD
	prefix  [8]byte
	counter uint32
	aad     string
	current *bytes.Reader
	done    bool
}

func newBackupDecryptReader(in io.Reader, key []byte, aad string) (*backupDecryptReader, error) {
	a, e := backupCipher(key, aad)
	if e != nil {
		return nil, e
	}
	r := &backupDecryptReader{in: bufio.NewReader(in), aead: a, aad: aad}
	header := make([]byte, len(backupMagic))
	if _, e = io.ReadFull(r.in, header); e != nil || string(header) != backupMagic {
		return nil, errors.New("invalid backup header")
	}
	if _, e = io.ReadFull(r.in, r.prefix[:]); e != nil {
		return nil, e
	}
	return r, nil
}
func (r *backupDecryptReader) Read(p []byte) (int, error) {
	if len(p) == 0 {
		return 0, nil
	}
	for {
		if r.current != nil && r.current.Len() > 0 {
			return r.current.Read(p)
		}
		if r.done {
			return 0, io.EOF
		}
		var length [4]byte
		if _, e := io.ReadFull(r.in, length[:]); e != nil {
			return 0, errors.New("backup truncated before authenticated end marker")
		}
		n := binary.BigEndian.Uint32(length[:])
		if n < 16 || n > backupChunk+16 || r.counter == ^uint32(0) {
			return 0, errors.New("invalid backup frame")
		}
		encrypted := make([]byte, n)
		if _, e := io.ReadFull(r.in, encrypted); e != nil {
			return 0, errors.New("truncated backup frame")
		}
		nonce := make([]byte, 12)
		copy(nonce, r.prefix[:])
		binary.BigEndian.PutUint32(nonce[8:], r.counter)
		additional := append([]byte(r.aad), nonce[8:]...)
		plain, e := r.aead.Open(nil, nonce, encrypted, additional)
		if e != nil {
			return 0, fmt.Errorf("backup authentication failed")
		}
		r.counter++
		if n == 16 {
			if _, e = r.in.ReadByte(); e != io.EOF {
				return 0, errors.New("unexpected backup trailing data")
			}
			r.done = true
			return 0, io.EOF
		}
		r.current = bytes.NewReader(plain)
	}
}

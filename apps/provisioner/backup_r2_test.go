package main

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"io"
	"os"
	"testing"
	"time"
)

// This opt-in integration check uploads only synthetic encrypted data.
func TestR2EncryptedRoundTrip(t *testing.T) {
	if os.Getenv("NBASE_TEST_R2") != "enabled" {
		t.Skip("R2 integration disabled")
	}
	remote, err := backupRemote()
	if err != nil || remote == nil {
		t.Fatal("R2 configuration unavailable")
	}
	ctx, cancel := context.WithTimeout(context.Background(), time.Minute)
	defer cancel()
	id, err := randomUUID()
	if err != nil {
		t.Fatal(err)
	}
	key := bytes.Repeat([]byte{42}, 32)
	plain := []byte("nbase synthetic encrypted backup connectivity probe")
	var ciphertext bytes.Buffer
	w, err := newBackupEncryptWriter(&ciphertext, key, backupAAD(fixtureID, id, "database"))
	if err != nil {
		t.Fatal(err)
	}
	if _, err = w.Write(plain); err != nil {
		t.Fatal(err)
	}
	if err = w.Close(); err != nil {
		t.Fatal(err)
	}
	digest := sha256.Sum256(ciphertext.Bytes())
	empty := sha256.Sum256(nil)
	resp, err := remote.request(ctx, "PUT", fixtureID, id, "database.enc", bytes.NewReader(ciphertext.Bytes()), int64(ciphertext.Len()), hex.EncodeToString(digest[:]))
	if err != nil {
		t.Fatal(err)
	}
	resp.Body.Close()
	defer func() {
		cleanup, cancel := context.WithTimeout(context.Background(), time.Minute)
		defer cancel()
		r, e := remote.request(cleanup, "DELETE", fixtureID, id, "database.enc", nil, 0, hex.EncodeToString(empty[:]))
		if e != nil {
			t.Error(e)
		} else {
			r.Body.Close()
		}
	}()
	resp, err = remote.request(ctx, "GET", fixtureID, id, "database.enc", nil, 0, hex.EncodeToString(empty[:]))
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	r, err := newBackupDecryptReader(resp.Body, key, backupAAD(fixtureID, id, "database"))
	if err != nil {
		t.Fatal(err)
	}
	got, err := io.ReadAll(r)
	if err != nil || !bytes.Equal(got, plain) {
		t.Fatal("remote encrypted roundtrip failed")
	}
}

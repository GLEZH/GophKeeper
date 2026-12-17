package crypto

import (
	"bytes"
	"errors"
	"testing"
)

// fastDeriver keeps the algorithm and lowers the costs to make tests quick
func fastDeriver() *KeyDeriver {
	return &KeyDeriver{time: 1, memory: 64, threads: 1}
}

func TestKeyDeriver(t *testing.T) {
	deriver := fastDeriver()
	keys, err := deriver.Derive("gopher", "master")
	if err != nil {
		t.Fatalf("Derive() error = %v", err)
	}
	if len(keys.Auth) != 2*keySize || len(keys.Encryption) != keySize {
		t.Fatalf("Derive() key sizes = %d, %d", len(keys.Auth), len(keys.Encryption))
	}
	if len(keys.Auth) > 72 {
		t.Fatal("authentication key does not fit the bcrypt limit of the server")
	}
	if bytes.Equal([]byte(keys.Auth), keys.Encryption) {
		t.Fatal("authentication and encryption keys are equal")
	}

	again, err := deriver.Derive("gopher", "master")
	if err != nil || again.Auth != keys.Auth || !bytes.Equal(again.Encryption, keys.Encryption) {
		t.Fatalf("Derive() is not deterministic: %v", err)
	}
	for _, credentials := range [][2]string{{"gopher", "other"}, {"other", "master"}} {
		other, err := deriver.Derive(credentials[0], credentials[1])
		if err != nil {
			t.Fatal(err)
		}
		if other.Auth == keys.Auth || bytes.Equal(other.Encryption, keys.Encryption) {
			t.Fatalf("Derive(%q, %q) repeats the keys of another input", credentials[0], credentials[1])
		}
	}
}

func TestNewKeyDeriver(t *testing.T) {
	deriver := NewKeyDeriver()
	if deriver.time != 3 || deriver.memory != 64*1024 || deriver.threads != 4 {
		t.Fatalf("NewKeyDeriver() = %+v", deriver)
	}
	keys, err := deriver.Derive("gopher", "master")
	if err != nil || len(keys.Encryption) != keySize {
		t.Fatalf("Derive() = %d bytes, %v", len(keys.Encryption), err)
	}
}

func TestCipher(t *testing.T) {
	cipher := NewCipher()
	key := bytes.Repeat([]byte{1}, keySize)
	plaintext, additional := []byte("secret data"), []byte("record id")

	sealed, err := cipher.Seal(key, plaintext, additional)
	if err != nil {
		t.Fatalf("Seal() error = %v", err)
	}
	if bytes.Contains(sealed, plaintext) {
		t.Fatal("Seal() keeps the plaintext")
	}
	opened, err := cipher.Open(key, sealed, additional)
	if err != nil || !bytes.Equal(opened, plaintext) {
		t.Fatalf("Open() = %q, %v", opened, err)
	}
	again, err := cipher.Seal(key, plaintext, additional)
	if err != nil || bytes.Equal(again, sealed) {
		t.Fatalf("Seal() repeats the ciphertext: %v", err)
	}

	empty, err := cipher.Seal(key, nil, nil)
	if err != nil {
		t.Fatal(err)
	}
	if opened, err = cipher.Open(key, empty, nil); err != nil || len(opened) != 0 {
		t.Fatalf("Open() of an empty message = %q, %v", opened, err)
	}
}

func TestCipherOpenRejectsChanges(t *testing.T) {
	cipher := NewCipher()
	key := bytes.Repeat([]byte{1}, keySize)
	sealed, err := cipher.Seal(key, []byte("secret data"), []byte("record id"))
	if err != nil {
		t.Fatal(err)
	}
	changed := bytes.Clone(sealed)
	changed[len(changed)-1] ^= 1

	tests := []struct {
		name       string
		key        []byte
		ciphertext []byte
		additional []byte
	}{
		{name: "another key", key: bytes.Repeat([]byte{2}, keySize), ciphertext: sealed, additional: []byte("record id")},
		{name: "another additional data", key: key, ciphertext: sealed, additional: []byte("other id")},
		{name: "changed ciphertext", key: key, ciphertext: changed, additional: []byte("record id")},
		{name: "short ciphertext", key: key, ciphertext: sealed[:4], additional: []byte("record id")},
		{name: "short key", key: key[:16], ciphertext: sealed, additional: []byte("record id")},
		{name: "empty key", ciphertext: sealed, additional: []byte("record id")},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			if opened, err := cipher.Open(test.key, test.ciphertext, test.additional); err == nil {
				t.Fatalf("Open() = %q, error = nil", opened)
			}
		})
	}
}

type brokenReader struct{}

func (brokenReader) Read([]byte) (int, error) { return 0, errors.New("no entropy") }

func TestCipherSealErrors(t *testing.T) {
	key := bytes.Repeat([]byte{1}, keySize)
	if _, err := NewCipher().Seal(key[:16], []byte("data"), nil); err == nil {
		t.Fatal("Seal() with a short key error = nil")
	}
	cipher := &Cipher{random: brokenReader{}}
	if _, err := cipher.Seal(key, []byte("data"), nil); err == nil {
		t.Fatal("Seal() without random data error = nil")
	}
}

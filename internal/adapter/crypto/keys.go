// Package crypto derives keys from the master password and encrypts secrets on the client
package crypto

import (
	"crypto/hkdf"
	"crypto/sha256"
	"encoding/hex"
	"fmt"

	"github.com/GLEZH/GophKeeper/internal/usecase/vault"
	"golang.org/x/crypto/argon2"
)

// Argon2id costs are the second recommended option of RFC 9106 Section 4
const (
	argonTime    = 3
	argonMemory  = 64 * 1024
	argonThreads = 4
)

const (
	keySize        = 32
	authInfo       = "gophkeeper auth"
	encryptionInfo = "gophkeeper encryption"
)

// KeyDeriver turns a master password into the keys of a user
type KeyDeriver struct {
	time    uint32
	memory  uint32
	threads uint8
}

// NewKeyDeriver creates a key deriver with the recommended Argon2id costs
func NewKeyDeriver() *KeyDeriver {
	return &KeyDeriver{time: argonTime, memory: argonMemory, threads: argonThreads}
}

// Derive computes the master key with Argon2id and splits it into two independent keys with HKDF
//
// The login is the salt, so every client of a user gets the same keys without
// asking the server. The authentication key is safe to send to the server: the
// master key and the encryption key cannot be computed from it
func (d *KeyDeriver) Derive(login, password string) (vault.Keys, error) {
	salt := sha256.Sum256([]byte(login))
	master := argon2.IDKey([]byte(password), salt[:], d.time, d.memory, d.threads, keySize)
	auth, err := hkdf.Key(sha256.New, master, nil, authInfo, keySize)
	if err != nil {
		return vault.Keys{}, fmt.Errorf("derive authentication key: %w", err)
	}
	encryption, err := hkdf.Key(sha256.New, master, nil, encryptionInfo, keySize)
	if err != nil {
		return vault.Keys{}, fmt.Errorf("derive encryption key: %w", err)
	}
	return vault.Keys{Auth: hex.EncodeToString(auth), Encryption: encryption}, nil
}

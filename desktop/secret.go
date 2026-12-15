package main

// The certificate password is sealed with the OS user's credentials where available (DPAPI on Windows);
// elsewhere with a random per-user key file.

import (
	"crypto/aes"
	"crypto/cipher"
	"crypto/rand"
	"errors"
	"os"
	"path/filepath"
)

// Leading byte of a sealed password; values are kept from earlier versions so old files still open.
const (
	formatLocal  = 2
	formatSystem = 3
)

func localKey() ([]byte, error) {
	f := filepath.Join(dataDir("fiscal"), "chave.bin")
	if b, err := os.ReadFile(f); err == nil && len(b) == 32 {
		return b, nil
	}
	k := make([]byte, 32)
	if _, err := rand.Read(k); err != nil {
		return nil, err
	}
	return k, os.WriteFile(f, k, 0o600)
}

// Layout [2][iv 12][tag 16][ciphertext] matches the Electron version this replaced.
func sealLocal(t string) ([]byte, error) {
	k, err := localKey()
	if err != nil {
		return nil, err
	}
	b, _ := aes.NewCipher(k)
	g, _ := cipher.NewGCM(b)
	iv := make([]byte, 12)
	if _, err := rand.Read(iv); err != nil {
		return nil, err
	}
	sealed := g.Seal(nil, iv, []byte(t), nil)
	ct, tag := sealed[:len(sealed)-16], sealed[len(sealed)-16:]
	out := append([]byte{formatLocal}, iv...)
	out = append(out, tag...)
	return append(out, ct...), nil
}

func unseal(b []byte) (string, error) {
	if len(b) > 29 && b[0] == formatLocal {
		k, err := localKey()
		if err != nil {
			return "", err
		}
		c, _ := aes.NewCipher(k)
		g, _ := cipher.NewGCM(c)
		x := append(append([]byte{}, b[29:]...), b[13:29]...)
		p, err := g.Open(nil, b[1:13], x, nil)
		return string(p), err
	}
	if len(b) > 1 && b[0] == formatSystem {
		return unsealSystem(b[1:])
	}
	return "", errors.New("unknown format")
}

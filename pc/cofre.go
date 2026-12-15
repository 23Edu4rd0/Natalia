package main

// A senha do certificado fica guardada cifrada. No Windows, pela proteção de dados do próprio sistema
// (só o seu usuário, neste computador, consegue abrir). No Linux, com uma chave aleatória só do seu usuário.

import (
	"crypto/aes"
	"crypto/cipher"
	"crypto/rand"
	"errors"
	"os"
)

func chaveLocal() ([]byte, error) {
	f := arqFiscal("chave.bin")
	if b, err := os.ReadFile(f); err == nil && len(b) == 32 {
		return b, nil
	}
	k := make([]byte, 32)
	if _, err := rand.Read(k); err != nil {
		return nil, err
	}
	return k, os.WriteFile(f, k, 0o600)
}

// formato 2 (o mesmo da versão anterior do app): [2][iv 12][etiqueta 16][texto cifrado]
func cifrarLocal(t string) ([]byte, error) {
	k, err := chaveLocal()
	if err != nil {
		return nil, err
	}
	b, _ := aes.NewCipher(k)
	g, _ := cipher.NewGCM(b)
	iv := make([]byte, 12)
	rand.Read(iv)
	sel := g.Seal(nil, iv, []byte(t), nil)
	x, tag := sel[:len(sel)-16], sel[len(sel)-16:]
	out := append([]byte{2}, iv...)
	out = append(out, tag...)
	return append(out, x...), nil
}

func decifrar(b []byte) (string, error) {
	if len(b) > 29 && b[0] == 2 {
		k, err := chaveLocal()
		if err != nil {
			return "", err
		}
		c, _ := aes.NewCipher(k)
		g, _ := cipher.NewGCM(c)
		x := append(append([]byte{}, b[29:]...), b[13:29]...)
		p, err := g.Open(nil, b[1:13], x, nil)
		return string(p), err
	}
	if len(b) > 1 && b[0] == 3 {
		return decifrarSistema(b[1:])
	}
	return "", errors.New("formato desconhecido")
}

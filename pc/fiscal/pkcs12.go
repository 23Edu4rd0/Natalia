// Leitura do certificado digital A1 (.pfx / PKCS#12) só com a biblioteca padrão do Go.
// Aceita os formatos de cifra usados por Windows, OpenSSL, Java e certificadoras:
// 3DES e RC2 (arquivos antigos) e PBES2 com AES (arquivos novos), com ou sem codificação BER.
package fiscal

import (
	"bytes"
	"crypto/aes"
	"crypto/cipher"
	"crypto/des"
	"crypto/hmac"
	"crypto/pbkdf2"
	"crypto/rsa"
	"crypto/sha1"
	"crypto/sha256"
	"crypto/sha512"
	"crypto/x509"
	"crypto/x509/pkix"
	"encoding/asn1"
	"errors"
	"hash"
	"unicode/utf16"
)

var (
	oidData          = asn1.ObjectIdentifier{1, 2, 840, 113549, 1, 7, 1}
	oidEncryptedData = asn1.ObjectIdentifier{1, 2, 840, 113549, 1, 7, 6}
	oidKeyBag        = asn1.ObjectIdentifier{1, 2, 840, 113549, 1, 12, 10, 1, 1}
	oidShroudedBag   = asn1.ObjectIdentifier{1, 2, 840, 113549, 1, 12, 10, 1, 2}
	oidCertBag       = asn1.ObjectIdentifier{1, 2, 840, 113549, 1, 12, 10, 1, 3}
	oidX509Cert      = asn1.ObjectIdentifier{1, 2, 840, 113549, 1, 9, 22, 1}

	oidPbeSHA3DES   = asn1.ObjectIdentifier{1, 2, 840, 113549, 1, 12, 1, 3}
	oidPbeSHA2DES   = asn1.ObjectIdentifier{1, 2, 840, 113549, 1, 12, 1, 4}
	oidPbeSHARC2128 = asn1.ObjectIdentifier{1, 2, 840, 113549, 1, 12, 1, 5}
	oidPbeSHARC240  = asn1.ObjectIdentifier{1, 2, 840, 113549, 1, 12, 1, 6}
	oidPBES2        = asn1.ObjectIdentifier{1, 2, 840, 113549, 1, 5, 13}
	oidPBKDF2       = asn1.ObjectIdentifier{1, 2, 840, 113549, 1, 5, 12}

	oidHmacSHA1   = asn1.ObjectIdentifier{1, 2, 840, 113549, 2, 7}
	oidHmacSHA224 = asn1.ObjectIdentifier{1, 2, 840, 113549, 2, 8}
	oidHmacSHA256 = asn1.ObjectIdentifier{1, 2, 840, 113549, 2, 9}
	oidHmacSHA384 = asn1.ObjectIdentifier{1, 2, 840, 113549, 2, 10}
	oidHmacSHA512 = asn1.ObjectIdentifier{1, 2, 840, 113549, 2, 11}

	oidAES128 = asn1.ObjectIdentifier{2, 16, 840, 1, 101, 3, 4, 1, 2}
	oidAES192 = asn1.ObjectIdentifier{2, 16, 840, 1, 101, 3, 4, 1, 22}
	oidAES256 = asn1.ObjectIdentifier{2, 16, 840, 1, 101, 3, 4, 1, 42}
	oidDESEDE = asn1.ObjectIdentifier{1, 2, 840, 113549, 3, 7}

	oidSHA1   = asn1.ObjectIdentifier{1, 3, 14, 3, 2, 26}
	oidSHA256 = asn1.ObjectIdentifier{2, 16, 840, 1, 101, 3, 4, 2, 1}
	oidSHA384 = asn1.ObjectIdentifier{2, 16, 840, 1, 101, 3, 4, 2, 2}
	oidSHA512 = asn1.ObjectIdentifier{2, 16, 840, 1, 101, 3, 4, 2, 3}
)

var errSenha = errors.New("senha")

type contentInfo struct {
	ContentType asn1.ObjectIdentifier
	Content     asn1.RawValue `asn1:"tag:0,explicit,optional"`
}
type pfxPdu struct {
	Version  int
	AuthSafe contentInfo
	MacData  macData `asn1:"optional"`
}
type digestInfo struct {
	Algorithm pkix.AlgorithmIdentifier
	Digest    []byte
}
type macData struct {
	Mac        digestInfo
	MacSalt    []byte
	Iterations int `asn1:"optional,default:1"`
}
type encryptedData struct {
	Version int
	Info    encryptedContentInfo
}
type encryptedContentInfo struct {
	ContentType asn1.ObjectIdentifier
	Algorithm   pkix.AlgorithmIdentifier
	Content     asn1.RawValue
}
type safeBag struct {
	Id         asn1.ObjectIdentifier
	Value      asn1.RawValue   `asn1:"tag:0,explicit"`
	Attributes []asn1.RawValue `asn1:"set,optional"`
}
type certBag struct {
	Id   asn1.ObjectIdentifier
	Data []byte `asn1:"tag:0,explicit"`
}
type encryptedPrivateKeyInfo struct {
	Algorithm pkix.AlgorithmIdentifier
	Data      []byte
}
type pbeParams struct {
	Salt       []byte
	Iterations int
}
type pbes2Params struct {
	Kdf pkix.AlgorithmIdentifier
	Enc pkix.AlgorithmIdentifier
}
type pbkdf2Params struct {
	Salt       []byte
	Iterations int
	KeyLength  int                      `asn1:"optional"`
	Prf        pkix.AlgorithmIdentifier `asn1:"optional"`
}

// lerPKCS12 devolve a chave privada RSA e os certificados do arquivo.
func lerPKCS12(arquivo []byte, senha string) (*rsa.PrivateKey, []*x509.Certificate, error) {
	der, err := berParaDer(arquivo)
	if err != nil {
		return nil, nil, err
	}
	var pfx pfxPdu
	if _, err := asn1.Unmarshal(der, &pfx); err != nil {
		return nil, nil, err
	}
	if !pfx.AuthSafe.ContentType.Equal(oidData) {
		return nil, nil, errors.New("pfx sem dados")
	}
	var conteudo []byte
	if _, err := asn1.Unmarshal(pfx.AuthSafe.Content.Bytes, &conteudo); err != nil {
		return nil, nil, err
	}
	// senhas possíveis: a digitada; se vazia, as duas formas que os programas usam para "sem senha"
	bmp := bmpString(senha)
	tentativas := [][]byte{bmp}
	if senha == "" {
		tentativas = append(tentativas, nil)
	}
	if len(pfx.MacData.Mac.Algorithm.Algorithm) > 0 {
		ok := false
		for _, p := range tentativas {
			if e := conferirMac(&pfx.MacData, conteudo, p); e == nil {
				tentativas, ok = [][]byte{p}, true
				break
			} else if e != errSenha {
				ok = true // MAC de tipo desconhecido: segue e deixa a decifragem dizer se a senha está certa
				break
			}
		}
		if !ok {
			return nil, nil, errSenha
		}
	}
	var seguros []contentInfo
	if _, err := asn1.Unmarshal(conteudo, &seguros); err != nil {
		return nil, nil, err
	}
	var bags []safeBag
	for _, ci := range seguros {
		var dados []byte
		switch {
		case ci.ContentType.Equal(oidData):
			if _, err := asn1.Unmarshal(ci.Content.Bytes, &dados); err != nil {
				return nil, nil, err
			}
		case ci.ContentType.Equal(oidEncryptedData):
			var ed encryptedData
			if _, err := asn1.Unmarshal(ci.Content.Bytes, &ed); err != nil {
				return nil, nil, err
			}
			cifrado, err := octetosImplicitos(ed.Info.Content)
			if err != nil {
				return nil, nil, err
			}
			if dados, err = decifrarPBE(ed.Info.Algorithm, cifrado, senha, tentativas); err != nil {
				return nil, nil, err
			}
		default:
			continue // ex.: envelopedData (com chave pública), que não é usado em A1
		}
		var bs []safeBag
		if _, err := asn1.Unmarshal(dados, &bs); err != nil {
			return nil, nil, err
		}
		bags = append(bags, bs...)
	}
	var chave *rsa.PrivateKey
	var certs []*x509.Certificate
	for _, b := range bags {
		switch {
		case b.Id.Equal(oidCertBag):
			var cb certBag
			if _, err := asn1.Unmarshal(b.Value.Bytes, &cb); err != nil || !cb.Id.Equal(oidX509Cert) {
				continue
			}
			if c, err := x509.ParseCertificate(cb.Data); err == nil {
				certs = append(certs, c)
			}
		case b.Id.Equal(oidKeyBag), b.Id.Equal(oidShroudedBag):
			if chave != nil {
				continue
			}
			pk := b.Value.FullBytes
			if b.Id.Equal(oidShroudedBag) {
				var ek encryptedPrivateKeyInfo
				if _, err := asn1.Unmarshal(b.Value.Bytes, &ek); err != nil {
					return nil, nil, err
				}
				if pk, err = decifrarPBE(ek.Algorithm, ek.Data, senha, tentativas); err != nil {
					return nil, nil, err
				}
			} else {
				pk = b.Value.Bytes
			}
			k, err := x509.ParsePKCS8PrivateKey(pk)
			if err != nil {
				if k1, e1 := x509.ParsePKCS1PrivateKey(pk); e1 == nil {
					k, err = k1, nil
				}
			}
			if err != nil {
				return nil, nil, err
			}
			r, ok := k.(*rsa.PrivateKey)
			if !ok {
				return nil, nil, errors.New("a chave do certificado não é RSA")
			}
			chave = r
		}
	}
	return chave, certs, nil
}

// octetosImplicitos lê "[0] IMPLICIT OCTET STRING", que pode vir em pedaços (BER construído).
func octetosImplicitos(v asn1.RawValue) ([]byte, error) {
	if !v.IsCompound {
		return v.Bytes, nil
	}
	var out []byte
	resto := v.Bytes
	for len(resto) > 0 {
		var parte []byte
		r, err := asn1.Unmarshal(resto, &parte)
		if err != nil {
			return nil, err
		}
		out, resto = append(out, parte...), r
	}
	return out, nil
}

func bmpString(s string) []byte {
	u := utf16.Encode([]rune(s))
	out := make([]byte, 0, 2*len(u)+2)
	for _, c := range u {
		out = append(out, byte(c>>8), byte(c))
	}
	return append(out, 0, 0)
}

func hashDoOID(o asn1.ObjectIdentifier) (func() hash.Hash, int) {
	switch {
	case o.Equal(oidSHA1), o.Equal(oidHmacSHA1):
		return sha1.New, 64
	case o.Equal(oidSHA256), o.Equal(oidHmacSHA256):
		return sha256.New, 64
	case o.Equal(oidHmacSHA224):
		return sha256.New224, 64
	case o.Equal(oidSHA384), o.Equal(oidHmacSHA384):
		return sha512.New384, 128
	case o.Equal(oidSHA512), o.Equal(oidHmacSHA512):
		return sha512.New, 128
	}
	return nil, 0
}

func conferirMac(m *macData, conteudo, senha []byte) error {
	h, v := hashDoOID(m.Mac.Algorithm.Algorithm)
	if h == nil {
		return errors.New("mac desconhecido")
	}
	k := kdfPKCS12(h, v, senha, m.MacSalt, m.Iterations, 3, h().Size())
	mac := hmac.New(h, k)
	mac.Write(conteudo)
	if !hmac.Equal(mac.Sum(nil), m.Mac.Digest) {
		return errSenha
	}
	return nil
}

// kdfPKCS12 é a derivação de chave do RFC 7292, apêndice B.2.
func kdfPKCS12(h func() hash.Hash, v int, senha, sal []byte, iter int, id byte, n int) []byte {
	estender := func(b []byte) []byte {
		if len(b) == 0 {
			return nil
		}
		out := make([]byte, v*((len(b)+v-1)/v))
		for i := range out {
			out[i] = b[i%len(b)]
		}
		return out
	}
	D := bytes.Repeat([]byte{id}, v)
	I := append(estender(sal), estender(senha)...)
	var out []byte
	for len(out) < n {
		hh := h()
		hh.Write(D)
		hh.Write(I)
		A := hh.Sum(nil)
		for j := 1; j < iter; j++ {
			hh = h()
			hh.Write(A)
			A = hh.Sum(nil)
		}
		out = append(out, A...)
		if len(out) >= n {
			break
		}
		B := make([]byte, v)
		for i := range B {
			B[i] = A[i%len(A)]
		}
		for j := 0; j < len(I); j += v {
			carry := 1
			for k := v - 1; k >= 0; k-- {
				s := int(I[j+k]) + int(B[k]) + carry
				I[j+k], carry = byte(s), s>>8
			}
		}
	}
	return out[:n]
}

func decifrarPBE(alg pkix.AlgorithmIdentifier, dados []byte, senha string, bmps [][]byte) ([]byte, error) {
	var bloco cipher.Block
	var iv []byte
	o := alg.Algorithm
	if o.Equal(oidPBES2) {
		var p pbes2Params
		if _, err := asn1.Unmarshal(alg.Parameters.FullBytes, &p); err != nil {
			return nil, err
		}
		if !p.Kdf.Algorithm.Equal(oidPBKDF2) {
			return nil, errors.New("derivação de chave não suportada")
		}
		var kp pbkdf2Params
		if _, err := asn1.Unmarshal(p.Kdf.Parameters.FullBytes, &kp); err != nil {
			return nil, err
		}
		prf := sha1.New
		if len(kp.Prf.Algorithm) > 0 {
			if prf, _ = hashDoOID(kp.Prf.Algorithm); prf == nil {
				return nil, errors.New("hash não suportado")
			}
		}
		if _, err := asn1.Unmarshal(p.Enc.Parameters.FullBytes, &iv); err != nil {
			return nil, err
		}
		tam := 0
		switch {
		case p.Enc.Algorithm.Equal(oidAES128):
			tam = 16
		case p.Enc.Algorithm.Equal(oidAES192):
			tam = 24
		case p.Enc.Algorithm.Equal(oidAES256):
			tam = 32
		case p.Enc.Algorithm.Equal(oidDESEDE):
			tam = 24
		default:
			return nil, errors.New("cifra não suportada")
		}
		if kp.KeyLength > 0 {
			tam = kp.KeyLength
		}
		k, err := pbkdf2.Key(prf, senha, kp.Salt, kp.Iterations, tam)
		if err != nil {
			return nil, err
		}
		if p.Enc.Algorithm.Equal(oidDESEDE) {
			bloco, err = des.NewTripleDESCipher(k)
		} else {
			bloco, err = aes.NewCipher(k)
		}
		if err != nil {
			return nil, err
		}
	} else {
		var p pbeParams
		if _, err := asn1.Unmarshal(alg.Parameters.FullBytes, &p); err != nil {
			return nil, err
		}
		var tentativaErr error = errSenha
		for _, bmp := range bmps {
			var err error
			k := func(n int) []byte { return kdfPKCS12(sha1.New, 64, bmp, p.Salt, p.Iterations, 1, n) }
			iv = kdfPKCS12(sha1.New, 64, bmp, p.Salt, p.Iterations, 2, 8)
			switch {
			case o.Equal(oidPbeSHA3DES):
				bloco, err = des.NewTripleDESCipher(k(24))
			case o.Equal(oidPbeSHA2DES):
				k16 := k(16)
				bloco, err = des.NewTripleDESCipher(append(k16, k16[:8]...))
			case o.Equal(oidPbeSHARC2128):
				bloco, err = novoRC2(k(16), 128)
			case o.Equal(oidPbeSHARC240):
				bloco, err = novoRC2(k(5), 40)
			default:
				return nil, errors.New("cifra não suportada")
			}
			if err != nil {
				return nil, err
			}
			if out, e := cbc(bloco, iv, dados); e == nil {
				return out, nil
			} else {
				tentativaErr = e
			}
		}
		return nil, tentativaErr
	}
	return cbc(bloco, iv, dados)
}

func cbc(b cipher.Block, iv, dados []byte) ([]byte, error) {
	bs := b.BlockSize()
	if len(dados) == 0 || len(dados)%bs != 0 || len(iv) != bs {
		return nil, errSenha
	}
	out := make([]byte, len(dados))
	cipher.NewCBCDecrypter(b, iv).CryptBlocks(out, dados)
	p := int(out[len(out)-1])
	if p == 0 || p > bs || p > len(out) {
		return nil, errSenha
	}
	for _, c := range out[len(out)-p:] {
		if int(c) != p {
			return nil, errSenha
		}
	}
	return out[:len(out)-p], nil
}

// berParaDer converte a codificação BER (tamanho indefinido, textos em pedaços), comum em .pfx
// gerados por Java e algumas certificadoras, para DER, que é o que encoding/asn1 lê.
func berParaDer(b []byte) ([]byte, error) {
	el, resto, err := berElemento(b, 0)
	if err != nil {
		return nil, err
	}
	_ = resto // sobras no fim do arquivo são ignoradas
	return el.der(), nil
}

type berEl struct {
	tag     []byte
	conteud []byte
}

func (e berEl) der() []byte {
	n := len(e.conteud)
	out := append([]byte{}, e.tag...)
	switch {
	case n < 0x80:
		out = append(out, byte(n))
	case n < 0x100:
		out = append(out, 0x81, byte(n))
	case n < 0x10000:
		out = append(out, 0x82, byte(n>>8), byte(n))
	case n < 0x1000000:
		out = append(out, 0x83, byte(n>>16), byte(n>>8), byte(n))
	default:
		out = append(out, 0x84, byte(n>>24), byte(n>>16), byte(n>>8), byte(n))
	}
	return append(out, e.conteud...)
}

func berElemento(b []byte, prof int) (berEl, []byte, error) {
	ruim := errors.New("arquivo danificado")
	if prof > 64 || len(b) < 2 {
		return berEl{}, nil, ruim
	}
	i := 1
	if b[0]&0x1f == 0x1f {
		for i < len(b) && b[i]&0x80 != 0 {
			i++
		}
		i++
	}
	if i >= len(b) {
		return berEl{}, nil, ruim
	}
	tag, construido := append([]byte{}, b[:i]...), b[0]&0x20 != 0
	l := int(b[i])
	i++
	var filhos []berEl
	var resto []byte
	var corpo []byte
	if l == 0x80 {
		if !construido {
			return berEl{}, nil, ruim
		}
		r := b[i:]
		for {
			if len(r) < 2 {
				return berEl{}, nil, ruim
			}
			if r[0] == 0 && r[1] == 0 {
				r = r[2:]
				break
			}
			f, rr, err := berElemento(r, prof+1)
			if err != nil {
				return berEl{}, nil, err
			}
			filhos, r = append(filhos, f), rr
		}
		resto = r
	} else {
		if l&0x80 != 0 {
			n := l & 0x7f
			if n == 0 || n > 4 || i+n > len(b) {
				return berEl{}, nil, ruim
			}
			l = 0
			for k := 0; k < n; k++ {
				l = l<<8 | int(b[i])
				i++
			}
		}
		if l < 0 || i+l > len(b) {
			return berEl{}, nil, ruim
		}
		c := b[i : i+l]
		resto = b[i+l:]
		if !construido {
			return berEl{tag, c}, resto, nil
		}
		for len(c) > 0 {
			f, rr, err := berElemento(c, prof+1)
			if err != nil {
				return berEl{}, nil, err
			}
			filhos, c = append(filhos, f), rr
		}
	}
	if len(tag) == 1 && tag[0] == 0x24 { // OCTET STRING em pedaços: junta tudo num só
		for _, f := range filhos {
			corpo = append(corpo, f.conteud...)
		}
		return berEl{[]byte{0x04}, corpo}, resto, nil
	}
	for _, f := range filhos {
		corpo = append(corpo, f.der()...)
	}
	return berEl{tag, corpo}, resto, nil
}

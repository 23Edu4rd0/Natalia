// Own PKCS#12 reader: golang.org/x/crypto/pkcs12 can't open PBES2/AES files (OpenSSL 3 and
// recent Windows exports), and A1 certificates come from many tools, some of them writing BER.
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

var errPassword = errors.New("wrong password")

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

func readPKCS12(file []byte, password string) (*rsa.PrivateKey, []*x509.Certificate, error) {
	der, err := berToDer(file)
	if err != nil {
		return nil, nil, err
	}
	var pfx pfxPdu
	if _, err := asn1.Unmarshal(der, &pfx); err != nil {
		return nil, nil, err
	}
	if !pfx.AuthSafe.ContentType.Equal(oidData) {
		return nil, nil, errors.New("pfx without data")
	}
	var content []byte
	if _, err := asn1.Unmarshal(pfx.AuthSafe.Content.Bytes, &content); err != nil {
		return nil, nil, err
	}
	// Tools disagree on how an empty password is encoded, so both forms are tried.
	candidates := [][]byte{bmpString(password)}
	if password == "" {
		candidates = append(candidates, nil)
	}
	if len(pfx.MacData.Mac.Algorithm.Algorithm) > 0 {
		ok := false
		for _, p := range candidates {
			if err := verifyMac(&pfx.MacData, content, p); err == nil {
				candidates, ok = [][]byte{p}, true
				break
			} else if err != errPassword {
				ok = true // unknown MAC algorithm: decryption padding will tell if the password is right
				break
			}
		}
		if !ok {
			return nil, nil, errPassword
		}
	}
	var safes []contentInfo
	if _, err := asn1.Unmarshal(content, &safes); err != nil {
		return nil, nil, err
	}
	var bags []safeBag
	for _, ci := range safes {
		var plain []byte
		switch {
		case ci.ContentType.Equal(oidData):
			if _, err := asn1.Unmarshal(ci.Content.Bytes, &plain); err != nil {
				return nil, nil, err
			}
		case ci.ContentType.Equal(oidEncryptedData):
			var ed encryptedData
			if _, err := asn1.Unmarshal(ci.Content.Bytes, &ed); err != nil {
				return nil, nil, err
			}
			sealed, err := implicitOctets(ed.Info.Content)
			if err != nil {
				return nil, nil, err
			}
			if plain, err = decryptPBE(ed.Info.Algorithm, sealed, password, candidates); err != nil {
				return nil, nil, err
			}
		default:
			continue // envelopedData (public-key protected) is never used by A1 certificates
		}
		var bs []safeBag
		if _, err := asn1.Unmarshal(plain, &bs); err != nil {
			return nil, nil, err
		}
		bags = append(bags, bs...)
	}
	var key *rsa.PrivateKey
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
			if key != nil {
				continue
			}
			pk := b.Value.Bytes
			if b.Id.Equal(oidShroudedBag) {
				var ek encryptedPrivateKeyInfo
				if _, err := asn1.Unmarshal(b.Value.Bytes, &ek); err != nil {
					return nil, nil, err
				}
				if pk, err = decryptPBE(ek.Algorithm, ek.Data, password, candidates); err != nil {
					return nil, nil, err
				}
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
				return nil, nil, errors.New("certificate key is not RSA")
			}
			key = r
		}
	}
	return key, certs, nil
}

// The encrypted content may arrive as a constructed BER string split in chunks.
func implicitOctets(v asn1.RawValue) ([]byte, error) {
	if !v.IsCompound {
		return v.Bytes, nil
	}
	var out []byte
	rest := v.Bytes
	for len(rest) > 0 {
		var chunk []byte
		r, err := asn1.Unmarshal(rest, &chunk)
		if err != nil {
			return nil, err
		}
		out, rest = append(out, chunk...), r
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

func hashForOID(o asn1.ObjectIdentifier) (func() hash.Hash, int) {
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

func verifyMac(m *macData, content, password []byte) error {
	h, v := hashForOID(m.Mac.Algorithm.Algorithm)
	if h == nil {
		return errors.New("unknown mac")
	}
	k := pkcs12KDF(h, v, password, m.MacSalt, m.Iterations, 3, h().Size())
	mac := hmac.New(h, k)
	mac.Write(content)
	if !hmac.Equal(mac.Sum(nil), m.Mac.Digest) {
		return errPassword
	}
	return nil
}

// RFC 7292 appendix B.2
func pkcs12KDF(h func() hash.Hash, v int, password, salt []byte, iter int, id byte, n int) []byte {
	extend := func(b []byte) []byte {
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
	I := append(extend(salt), extend(password)...)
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

func decryptPBE(alg pkix.AlgorithmIdentifier, data []byte, password string, bmps [][]byte) ([]byte, error) {
	o := alg.Algorithm
	if !o.Equal(oidPBES2) {
		var p pbeParams
		if _, err := asn1.Unmarshal(alg.Parameters.FullBytes, &p); err != nil {
			return nil, err
		}
		lastErr := errPassword
		for _, bmp := range bmps {
			key := func(n int) []byte { return pkcs12KDF(sha1.New, 64, bmp, p.Salt, p.Iterations, 1, n) }
			iv := pkcs12KDF(sha1.New, 64, bmp, p.Salt, p.Iterations, 2, 8)
			var block cipher.Block
			var err error
			switch {
			case o.Equal(oidPbeSHA3DES):
				block, err = des.NewTripleDESCipher(key(24))
			case o.Equal(oidPbeSHA2DES):
				k16 := key(16)
				block, err = des.NewTripleDESCipher(append(k16, k16[:8]...))
			case o.Equal(oidPbeSHARC2128):
				block, err = newRC2(key(16), 128)
			case o.Equal(oidPbeSHARC240):
				block, err = newRC2(key(5), 40)
			default:
				return nil, errors.New("unsupported cipher")
			}
			if err != nil {
				return nil, err
			}
			out, err := cbcDecrypt(block, iv, data)
			if err == nil {
				return out, nil
			}
			lastErr = err
		}
		return nil, lastErr
	}

	var p pbes2Params
	if _, err := asn1.Unmarshal(alg.Parameters.FullBytes, &p); err != nil {
		return nil, err
	}
	if !p.Kdf.Algorithm.Equal(oidPBKDF2) {
		return nil, errors.New("unsupported key derivation")
	}
	var kp pbkdf2Params
	if _, err := asn1.Unmarshal(p.Kdf.Parameters.FullBytes, &kp); err != nil {
		return nil, err
	}
	prf := sha1.New
	if len(kp.Prf.Algorithm) > 0 {
		if prf, _ = hashForOID(kp.Prf.Algorithm); prf == nil {
			return nil, errors.New("unsupported hash")
		}
	}
	var iv []byte
	if _, err := asn1.Unmarshal(p.Enc.Parameters.FullBytes, &iv); err != nil {
		return nil, err
	}
	size := 0
	switch {
	case p.Enc.Algorithm.Equal(oidAES128):
		size = 16
	case p.Enc.Algorithm.Equal(oidAES192):
		size = 24
	case p.Enc.Algorithm.Equal(oidAES256):
		size = 32
	case p.Enc.Algorithm.Equal(oidDESEDE):
		size = 24
	default:
		return nil, errors.New("unsupported cipher")
	}
	if kp.KeyLength > 0 {
		size = kp.KeyLength
	}
	// PBES2 takes the password as raw UTF-8, unlike the legacy PKCS#12 schemes (BMPString).
	k, err := pbkdf2.Key(prf, password, kp.Salt, kp.Iterations, size)
	if err != nil {
		return nil, err
	}
	var block cipher.Block
	if p.Enc.Algorithm.Equal(oidDESEDE) {
		block, err = des.NewTripleDESCipher(k)
	} else {
		block, err = aes.NewCipher(k)
	}
	if err != nil {
		return nil, err
	}
	return cbcDecrypt(block, iv, data)
}

func cbcDecrypt(b cipher.Block, iv, data []byte) ([]byte, error) {
	bs := b.BlockSize()
	if len(data) == 0 || len(data)%bs != 0 || len(iv) != bs {
		return nil, errPassword
	}
	out := make([]byte, len(data))
	cipher.NewCBCDecrypter(b, iv).CryptBlocks(out, data)
	p := int(out[len(out)-1])
	if p == 0 || p > bs || p > len(out) {
		return nil, errPassword
	}
	for _, c := range out[len(out)-p:] {
		if int(c) != p {
			return nil, errPassword
		}
	}
	return out[:len(out)-p], nil
}

// encoding/asn1 only reads DER, but Java and some certificate authorities write BER
// (indefinite lengths, chunked strings).
func berToDer(b []byte) ([]byte, error) {
	n, _, err := berElement(b, 0)
	if err != nil {
		return nil, err
	}
	return n.der(), nil // trailing bytes are ignored: some exporters append padding
}

type berNode struct {
	tag     []byte
	content []byte
}

func (e berNode) der() []byte {
	n := len(e.content)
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
	return append(out, e.content...)
}

func berElement(b []byte, depth int) (berNode, []byte, error) {
	bad := errors.New("corrupted file")
	if depth > 64 || len(b) < 2 {
		return berNode{}, nil, bad
	}
	i := 1
	if b[0]&0x1f == 0x1f {
		for i < len(b) && b[i]&0x80 != 0 {
			i++
		}
		i++
	}
	if i >= len(b) {
		return berNode{}, nil, bad
	}
	tag, constructed := append([]byte{}, b[:i]...), b[0]&0x20 != 0
	l := int(b[i])
	i++
	var children []berNode
	var rest []byte
	if l == 0x80 {
		if !constructed {
			return berNode{}, nil, bad
		}
		r := b[i:]
		for {
			if len(r) < 2 {
				return berNode{}, nil, bad
			}
			if r[0] == 0 && r[1] == 0 {
				r = r[2:]
				break
			}
			c, rr, err := berElement(r, depth+1)
			if err != nil {
				return berNode{}, nil, err
			}
			children, r = append(children, c), rr
		}
		rest = r
	} else {
		if l&0x80 != 0 {
			n := l & 0x7f
			if n == 0 || n > 4 || i+n > len(b) {
				return berNode{}, nil, bad
			}
			l = 0
			for k := 0; k < n; k++ {
				l = l<<8 | int(b[i])
				i++
			}
		}
		if l < 0 || i+l > len(b) {
			return berNode{}, nil, bad
		}
		c := b[i : i+l]
		rest = b[i+l:]
		if !constructed {
			return berNode{tag, c}, rest, nil
		}
		for len(c) > 0 {
			child, rr, err := berElement(c, depth+1)
			if err != nil {
				return berNode{}, nil, err
			}
			children, c = append(children, child), rr
		}
	}
	var body []byte
	if len(tag) == 1 && tag[0] == 0x24 { // DER forbids chunked OCTET STRING
		for _, c := range children {
			body = append(body, c.content...)
		}
		return berNode{[]byte{0x04}, body}, rest, nil
	}
	for _, c := range children {
		body = append(body, c.der()...)
	}
	return berNode{tag, body}, rest, nil
}

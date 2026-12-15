// Package fiscal opens A1 certificates, signs NF-e/NFC-e XML and talks to SEFAZ web services.
// It must produce byte-identical signatures to the Android implementation (Fiscal.kt).
package fiscal

import (
	"bytes"
	"context"
	"crypto"
	"crypto/rand"
	"crypto/rsa"
	"crypto/sha1"
	"crypto/tls"
	"crypto/x509"
	"embed"
	"encoding/base64"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/http/httptrace"
	"net/url"
	"os"
	"regexp"
	"strings"
	"sync"
	"sync/atomic"
	"syscall"
	"time"
)

// Error carries a message meant for the store owner (shown as is in the app, in Portuguese).
type Error struct{ Msg string }

func (e *Error) Error() string { return e.Msg }

// Offline means SEFAZ was not reached. Maybe is set when the request may have arrived and only
// the answer was lost: the app must then query the note before reissuing its number.
type Offline struct {
	Msg   string
	Maybe bool
}

func (e *Offline) Error() string { return e.Msg }

func fail(f string, a ...any) error { return &Error{fmt.Sprintf(f, a...)} }

type Cert struct {
	Key        *rsa.PrivateKey
	Chain      []*x509.Certificate // the store's certificate first
	Holder     string
	CNPJ       string
	ValidUntil int64 // unix milliseconds, as the app expects
}

func OpenCert(pfx []byte, password string) (*Cert, error) {
	key, certs, err := readPKCS12(pfx, password)
	if errors.Is(err, errPassword) {
		return nil, fail("Não foi possível abrir o certificado: a senha está errada ou o arquivo não é um certificado A1 (.pfx).")
	}
	if err != nil {
		return nil, fail("Este arquivo não é um certificado digital A1 válido.")
	}
	if key == nil {
		return nil, fail("Este arquivo não tem a chave privada. Use o certificado A1 completo (.pfx com senha).")
	}
	if len(certs) == 0 {
		return nil, fail("Este arquivo não tem o certificado.")
	}
	// Files also carry the CA chain, in any order; the leaf is the one matching the private key.
	leaf := certs[0]
	for _, c := range certs {
		if pk, ok := c.PublicKey.(*rsa.PublicKey); ok && pk.N.Cmp(key.N) == 0 {
			leaf = c
			break
		}
	}
	chain := []*x509.Certificate{leaf}
	for _, c := range certs {
		if c != leaf {
			chain = append(chain, c)
		}
	}
	cn := leaf.Subject.CommonName
	return &Cert{
		Key: key, Chain: chain,
		Holder:     strings.TrimSpace(strings.SplitN(cn, ":", 2)[0]),
		CNPJ:       cnpjFromCert(leaf.Raw, cn),
		ValidUntil: leaf.NotAfter.UnixMilli(),
	}, nil
}

var fourteenDigits = regexp.MustCompile(`\d{14}`)

// ICP-Brasil stores the CNPJ in otherName 2.16.76.1.3.3; older certificates only have it after
// "NAME:" in the CN.
func cnpjFromCert(der []byte, cn string) string {
	oid := []byte{0x06, 0x05, 0x60, 0x4c, 0x01, 0x03, 0x03}
	if i := bytes.Index(der, oid); i >= 0 {
		end := min(i+len(oid)+40, len(der))
		if m := fourteenDigits.Find(der[i+len(oid) : end]); m != nil {
			return string(m)
		}
	}
	if p := strings.SplitN(cn, ":", 2); len(p) == 2 {
		if m := fourteenDigits.FindString(p[1]); m != "" {
			return m
		}
	}
	return ""
}

const (
	dsigNS = "http://www.w3.org/2000/09/xmldsig#"
	c14nNS = "http://www.w3.org/TR/2001/REC-xml-c14n-20010315"
	nfeNS  = "http://www.portalfiscal.inf.br/nfe"
)

var idAttr = regexp.MustCompile(`\bId="([^"]+)"`)

// Sign signs the element <tag Id="..."> and places the signature right after it.
// The app builds the XML already canonical, so C14N reduces to inheriting the default namespace.
func Sign(xml, tag string, c *Cert) (signed, digest string, err error) {
	start := strings.Index(xml, "<"+tag+" ")
	if start < 0 {
		return "", "", fail("XML sem a tag %s", tag)
	}
	closeTag := "</" + tag + ">"
	f := strings.Index(xml[start:], closeTag)
	if f < 0 {
		return "", "", fail("XML sem o fim de %s", tag)
	}
	end := start + f + len(closeTag)
	elem := xml[start:end]
	opening := elem[:strings.Index(elem, ">")]
	m := idAttr.FindStringSubmatch(opening)
	if m == nil {
		return "", "", fail("A tag %s não tem Id", tag)
	}
	canon := elem
	if !strings.Contains(opening, "xmlns=") {
		canon = "<" + tag + ` xmlns="` + nfeNS + `"` + elem[len(tag)+1:]
	}
	h := sha1.Sum([]byte(canon))
	digest = base64.StdEncoding.EncodeToString(h[:])
	signedInfo := `<CanonicalizationMethod Algorithm="` + c14nNS + `"></CanonicalizationMethod><SignatureMethod Algorithm="` + dsigNS + `rsa-sha1"></SignatureMethod>` +
		`<Reference URI="#` + m[1] + `"><Transforms><Transform Algorithm="` + dsigNS + `enveloped-signature"></Transform><Transform Algorithm="` + c14nNS + `"></Transform></Transforms>` +
		`<DigestMethod Algorithm="` + dsigNS + `sha1"></DigestMethod><DigestValue>` + digest + `</DigestValue></Reference>`
	value, err := SignText(`<SignedInfo xmlns="`+dsigNS+`">`+signedInfo+`</SignedInfo>`, c)
	if err != nil {
		return "", "", err
	}
	sig := `<Signature xmlns="` + dsigNS + `"><SignedInfo>` + signedInfo + `</SignedInfo><SignatureValue>` + value + `</SignatureValue>` +
		`<KeyInfo><X509Data><X509Certificate>` + base64.StdEncoding.EncodeToString(c.Chain[0].Raw) + `</X509Certificate></X509Data></KeyInfo></Signature>`
	return xml[:end] + sig + xml[end:], digest, nil
}

// SignText returns a base64 RSA-SHA1 signature (also used by the offline NFC-e QR code).
func SignText(text string, c *Cert) (string, error) {
	h := sha1.Sum([]byte(text))
	s, err := rsa.SignPKCS1v15(rand.Reader, c.Key, crypto.SHA1, h[:])
	if err != nil {
		return "", fail("Não foi possível assinar: %v", err)
	}
	return base64.StdEncoding.EncodeToString(s), nil
}

var faultText = regexp.MustCompile(`<(?:\w+:)?Text[^>]*>([^<]+)<`)

// Send posts body to a SEFAZ web service and returns the content of nfeResultMsg.
// connectTimeout is short and fixed; wait only starts once connected, because a slow answer
// (unlike a failed connection) may mean the note was authorized.
func Send(c *Cert, roots *x509.CertPool, endpoint, service, method, body string, wait time.Duration) (string, error) {
	u, err := url.Parse(endpoint)
	if err != nil || u.Scheme != "https" || u.Host == "" {
		return "", fail("Endereço da SEFAZ inválido.")
	}
	envelope := `<?xml version="1.0" encoding="utf-8"?><soap12:Envelope xmlns:xsi="http://www.w3.org/2001/XMLSchema-instance" xmlns:xsd="http://www.w3.org/2001/XMLSchema" xmlns:soap12="http://www.w3.org/2003/05/soap-envelope"><soap12:Body>` +
		`<nfeDadosMsg xmlns="http://www.portalfiscal.inf.br/nfe/wsdl/` + service + `">` + body + `</nfeDadosMsg></soap12:Body></soap12:Envelope>`
	client := sefazClient(c, roots)
	var connected atomic.Bool
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	timer := time.AfterFunc(connectTimeout, cancel)
	ctx = httptrace.WithClientTrace(ctx, &httptrace.ClientTrace{
		GotConn: func(httptrace.GotConnInfo) {
			connected.Store(true)
			timer.Reset(wait)
		},
	})
	req, _ := http.NewRequestWithContext(ctx, "POST", u.String(), strings.NewReader(envelope))
	req.Header.Set("Content-Type", `application/soap+xml; charset=utf-8; action="http://www.portalfiscal.inf.br/nfe/wsdl/`+service+`/`+method+`"`)
	res, err := client.Do(req)
	var raw []byte
	if err == nil {
		raw, err = io.ReadAll(io.LimitReader(res.Body, 64<<20))
		res.Body.Close()
	}
	timer.Stop()
	if err != nil {
		return "", classify(err, ctx.Err() != nil, connected.Load())
	}
	s := string(raw)
	if i := strings.Index(s, "<nfeResultMsg"); i >= 0 {
		a := strings.Index(s[i:], ">") + i + 1
		b := strings.LastIndex(s, "</nfeResultMsg>")
		if b > a {
			return s[a:b], nil
		}
	}
	extra := ""
	if m := faultText.FindStringSubmatch(s); m != nil {
		extra = ": " + m[1]
	}
	return "", fail("A SEFAZ respondeu com erro %d%s.", res.StatusCode, extra)
}

const connectTimeout = 15 * time.Second

func classify(err error, timedOut, connected bool) error {
	var dnsErr *net.DNSError
	var unknownCA x509.UnknownAuthorityError
	var hostErr x509.HostnameError
	var invalid x509.CertificateInvalidError
	var alert tls.AlertError
	var verify *tls.CertificateVerificationError
	switch {
	case timedOut:
		if connected {
			return &Offline{"A SEFAZ demorou demais para responder.", true}
		}
		return &Offline{"Não foi possível conectar na SEFAZ.", false}
	case errors.As(err, &dnsErr):
		return &Offline{"Sem internet ou o endereço da SEFAZ não respondeu.", false}
	case errors.As(err, &unknownCA), errors.As(err, &hostErr), errors.As(err, &invalid), errors.As(err, &alert), errors.As(err, &verify),
		strings.Contains(err.Error(), "tls:"):
		return fail("A conexão segura com a SEFAZ falhou (%v). Confira se o certificado é da loja e está válido.", err)
	case errors.Is(err, syscall.ECONNRESET), errors.Is(err, io.EOF), errors.Is(err, io.ErrUnexpectedEOF):
		return &Offline{"Não foi possível conectar na SEFAZ.", connected}
	case errors.Is(err, syscall.ECONNREFUSED), errors.Is(err, syscall.ENETUNREACH), errors.Is(err, syscall.EHOSTUNREACH), errors.Is(err, os.ErrDeadlineExceeded):
		return &Offline{"Não foi possível conectar na SEFAZ.", false}
	}
	var op *net.OpError
	if errors.As(err, &op) {
		return &Offline{"Não foi possível conectar na SEFAZ.", connected && op.Op != "dial"}
	}
	return fail("Erro de comunicação com a SEFAZ: %v", err)
}

type clientKey struct {
	c *Cert
	r *x509.CertPool
}

var (
	clientsMu sync.Mutex
	clients   = map[clientKey]*http.Client{}
)

// Reusing the TLS connection matters: a SEFAZ handshake with client certificate costs seconds.
func sefazClient(c *Cert, roots *x509.CertPool) *http.Client {
	clientsMu.Lock()
	defer clientsMu.Unlock()
	if cl, ok := clients[clientKey{c, roots}]; ok {
		return cl
	}
	chain := make([][]byte, len(c.Chain))
	for i, x := range c.Chain {
		chain[i] = x.Raw
	}
	cfg := &tls.Config{
		MinVersion:   tls.VersionTLS12,
		RootCAs:      roots,
		Certificates: []tls.Certificate{{Certificate: chain, PrivateKey: c.Key, Leaf: c.Chain[0]}},
		// Some SEFAZ servers only ask for the client certificate through renegotiation.
		Renegotiation: tls.RenegotiateFreelyAsClient,
	}
	tr := &http.Transport{
		Proxy:               http.ProxyFromEnvironment,
		DialContext:         (&net.Dialer{Timeout: connectTimeout, KeepAlive: 30 * time.Second}).DialContext,
		TLSClientConfig:     cfg,
		TLSHandshakeTimeout: connectTimeout,
		IdleConnTimeout:     60 * time.Second,
	}
	cl := &http.Client{Transport: tr}
	for k, v := range clients {
		v.CloseIdleConnections()
		delete(clients, k)
	}
	clients[clientKey{c, roots}] = cl
	return cl
}

//go:embed icp/*.crt
var icpFiles embed.FS

var (
	rootsOnce sync.Once
	rootsPool *x509.CertPool
)

// Roots trusts the system CAs plus ICP-Brasil, which most SEFAZ servers chain to and which
// operating systems don't ship.
func Roots() *x509.CertPool {
	rootsOnce.Do(func() {
		p, err := x509.SystemCertPool()
		if err != nil || p == nil {
			p = x509.NewCertPool()
		}
		entries, _ := icpFiles.ReadDir("icp")
		for _, e := range entries {
			if b, err := icpFiles.ReadFile("icp/" + e.Name()); err == nil {
				p.AppendCertsFromPEM(b)
			}
		}
		rootsPool = p
	})
	return rootsPool
}

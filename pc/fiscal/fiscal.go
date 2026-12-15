// Package fiscal é o núcleo fiscal do app de computador, o mesmo que o Fiscal.kt faz no Android:
// abre o certificado A1 (.pfx), assina o XML (RSA-SHA1, C14N) e conversa com a SEFAZ por HTTPS
// com o certificado do cliente. Usa só a biblioteca padrão do Go.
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
	"sync/atomic"
	"syscall"
	"time"
)

// Erro é uma falha explicada para a pessoa (vai direto para a tela).
type Erro struct{ Msg string }

func (e *Erro) Error() string { return e.Msg }

// SemConexao: não chegou à SEFAZ (Talvez = pode ter chegado e a resposta é que se perdeu).
type SemConexao struct {
	Msg    string
	Talvez bool
}

func (e *SemConexao) Error() string { return e.Msg }

func erro(f string, a ...any) error { return &Erro{fmt.Sprintf(f, a...)} }

// Cert é o certificado da loja já aberto.
type Cert struct {
	Chave    *rsa.PrivateKey
	Cadeia   []*x509.Certificate // o da loja primeiro
	Titular  string
	CNPJ     string
	Validade int64 // milissegundos, como no app
}

// AbrirCert abre o .pfx com a senha.
func AbrirCert(pfx []byte, senha string) (*Cert, error) {
	chave, certs, err := lerPKCS12(pfx, senha)
	if errors.Is(err, errSenha) {
		return nil, erro("Não foi possível abrir o certificado: a senha está errada ou o arquivo não é um certificado A1 (.pfx).")
	}
	if err != nil {
		return nil, erro("Este arquivo não é um certificado digital A1 válido.")
	}
	if chave == nil {
		return nil, erro("Este arquivo não tem a chave privada. Use o certificado A1 completo (.pfx com senha).")
	}
	if len(certs) == 0 {
		return nil, erro("Este arquivo não tem o certificado.")
	}
	// o certificado da loja é o que tem a mesma chave pública da chave privada
	loja := certs[0]
	for _, c := range certs {
		if pk, ok := c.PublicKey.(*rsa.PublicKey); ok && pk.N.Cmp(chave.N) == 0 {
			loja = c
			break
		}
	}
	cadeia := []*x509.Certificate{loja}
	for _, c := range certs {
		if c != loja {
			cadeia = append(cadeia, c)
		}
	}
	cn := loja.Subject.CommonName
	return &Cert{
		Chave: chave, Cadeia: cadeia,
		Titular:  strings.TrimSpace(strings.SplitN(cn, ":", 2)[0]),
		CNPJ:     cnpjDoCert(loja.Raw, cn),
		Validade: loja.NotAfter.UnixMilli(),
	}, nil
}

var catorze = regexp.MustCompile(`\d{14}`)

// cnpjDoCert: campo "outro nome" 2.16.76.1.3.3 ou o fim do nome (NOME:CNPJ).
func cnpjDoCert(der []byte, cn string) string {
	oid := []byte{0x06, 0x05, 0x60, 0x4c, 0x01, 0x03, 0x03}
	if i := bytes.Index(der, oid); i >= 0 {
		fim := i + len(oid) + 40
		if fim > len(der) {
			fim = len(der)
		}
		if m := catorze.Find(der[i+len(oid) : fim]); m != nil {
			return string(m)
		}
	}
	if p := strings.SplitN(cn, ":", 2); len(p) == 2 {
		if m := catorze.FindString(p[1]); m != "" {
			return m
		}
	}
	return ""
}

const (
	ds   = "http://www.w3.org/2000/09/xmldsig#"
	c14n = "http://www.w3.org/TR/2001/REC-xml-c14n-20010315"
	nfe  = "http://www.portalfiscal.inf.br/nfe"
)

var reId = regexp.MustCompile(`\bId="([^"]+)"`)

// Assinar assina o elemento [tag] (que tem atributo Id) e põe a assinatura logo depois dele.
// O XML já vem em forma canônica (o app monta assim).
func Assinar(xml, tag string, c *Cert) (assinado, digest string, err error) {
	ini := strings.Index(xml, "<"+tag+" ")
	if ini < 0 {
		return "", "", erro("XML sem a tag %s", tag)
	}
	fimTag := "</" + tag + ">"
	f := strings.Index(xml[ini:], fimTag)
	if f < 0 {
		return "", "", erro("XML sem o fim de %s", tag)
	}
	fim := ini + f + len(fimTag)
	elem := xml[ini:fim]
	abertura := elem[:strings.Index(elem, ">")]
	m := reId.FindStringSubmatch(abertura)
	if m == nil {
		return "", "", erro("A tag %s não tem Id", tag)
	}
	canon := elem
	if !strings.Contains(abertura, "xmlns=") {
		canon = "<" + tag + ` xmlns="` + nfe + `"` + elem[len(tag)+1:]
	}
	h := sha1.Sum([]byte(canon))
	digest = base64.StdEncoding.EncodeToString(h[:])
	corpoSI := `<CanonicalizationMethod Algorithm="` + c14n + `"></CanonicalizationMethod><SignatureMethod Algorithm="` + ds + `rsa-sha1"></SignatureMethod>` +
		`<Reference URI="#` + m[1] + `"><Transforms><Transform Algorithm="` + ds + `enveloped-signature"></Transform><Transform Algorithm="` + c14n + `"></Transform></Transforms>` +
		`<DigestMethod Algorithm="` + ds + `sha1"></DigestMethod><DigestValue>` + digest + `</DigestValue></Reference>`
	valor, err := AssinarTexto(`<SignedInfo xmlns="`+ds+`">`+corpoSI+`</SignedInfo>`, c)
	if err != nil {
		return "", "", err
	}
	sig := `<Signature xmlns="` + ds + `"><SignedInfo>` + corpoSI + `</SignedInfo><SignatureValue>` + valor + `</SignatureValue>` +
		`<KeyInfo><X509Data><X509Certificate>` + base64.StdEncoding.EncodeToString(c.Cadeia[0].Raw) + `</X509Certificate></X509Data></KeyInfo></Signature>`
	return xml[:fim] + sig + xml[fim:], digest, nil
}

// AssinarTexto: RSA-SHA1 em base64 (usado também no QR Code de contingência).
func AssinarTexto(texto string, c *Cert) (string, error) {
	h := sha1.Sum([]byte(texto))
	s, err := rsa.SignPKCS1v15(rand.Reader, c.Chave, crypto.SHA1, h[:])
	if err != nil {
		return "", erro("Não foi possível assinar: %v", err)
	}
	return base64.StdEncoding.EncodeToString(s), nil
}

var reFalha = regexp.MustCompile(`<(?:\w+:)?Text[^>]*>([^<]+)<`)

// Enviar manda [corpo] ao webservice da SEFAZ e devolve o conteúdo de nfeResultMsg.
func Enviar(c *Cert, raizes *x509.CertPool, endereco, servico, metodo, corpo string, tempo time.Duration) (string, error) {
	u, err := url.Parse(endereco)
	if err != nil || u.Scheme != "https" || u.Host == "" {
		return "", erro("Endereço da SEFAZ inválido.")
	}
	env := `<?xml version="1.0" encoding="utf-8"?><soap12:Envelope xmlns:xsi="http://www.w3.org/2001/XMLSchema-instance" xmlns:xsd="http://www.w3.org/2001/XMLSchema" xmlns:soap12="http://www.w3.org/2003/05/soap-envelope"><soap12:Body>` +
		`<nfeDadosMsg xmlns="http://www.portalfiscal.inf.br/nfe/wsdl/` + servico + `">` + corpo + `</nfeDadosMsg></soap12:Body></soap12:Envelope>`
	cliente := clienteSefaz(c, raizes)
	var conectou atomic.Bool
	ctx, cancelar := context.WithCancel(context.Background())
	defer cancelar()
	// até conectar: 15 s; depois de conectado, o tempo que o app pediu para a resposta
	relogio := time.AfterFunc(15*time.Second, cancelar)
	ctx = httptrace.WithClientTrace(ctx, &httptrace.ClientTrace{
		GotConn: func(httptrace.GotConnInfo) {
			conectou.Store(true)
			relogio.Reset(tempo)
		},
	})
	req, _ := http.NewRequestWithContext(ctx, "POST", u.String(), strings.NewReader(env))
	req.Header.Set("Content-Type", `application/soap+xml; charset=utf-8; action="http://www.portalfiscal.inf.br/nfe/wsdl/`+servico+`/`+metodo+`"`)
	r, err := cliente.Do(req)
	var resp []byte
	if err == nil {
		resp, err = io.ReadAll(io.LimitReader(r.Body, 64<<20))
		r.Body.Close()
	}
	relogio.Stop()
	if err != nil {
		return "", traduzir(err, ctx.Err() != nil, conectou.Load())
	}
	s := string(resp)
	if ini := strings.Index(s, "<nfeResultMsg"); ini >= 0 {
		a := strings.Index(s[ini:], ">") + ini + 1
		b := strings.LastIndex(s, "</nfeResultMsg>")
		if b > a {
			return s[a:b], nil
		}
	}
	extra := ""
	if m := reFalha.FindStringSubmatch(s); m != nil {
		extra = ": " + m[1]
	}
	return "", erro("A SEFAZ respondeu com erro %d%s.", r.StatusCode, extra)
}

func traduzir(err error, estourou, conectou bool) error {
	var dns *net.DNSError
	var cert x509.UnknownAuthorityError
	var host x509.HostnameError
	var inv x509.CertificateInvalidError
	var alerta tls.AlertError
	var recCert *tls.CertificateVerificationError
	switch {
	case estourou:
		if conectou {
			return &SemConexao{"A SEFAZ demorou demais para responder.", true}
		}
		return &SemConexao{"Não foi possível conectar na SEFAZ.", false}
	case errors.As(err, &dns):
		return &SemConexao{"Sem internet ou o endereço da SEFAZ não respondeu.", false}
	case errors.As(err, &cert), errors.As(err, &host), errors.As(err, &inv), errors.As(err, &alerta), errors.As(err, &recCert),
		strings.Contains(err.Error(), "tls:"):
		return erro("A conexão segura com a SEFAZ falhou (%v). Confira se o certificado é da loja e está válido.", err)
	case errors.Is(err, syscall.ECONNRESET), errors.Is(err, io.EOF), errors.Is(err, io.ErrUnexpectedEOF):
		return &SemConexao{"Não foi possível conectar na SEFAZ.", conectou}
	case errors.Is(err, syscall.ECONNREFUSED), errors.Is(err, syscall.ENETUNREACH), errors.Is(err, syscall.EHOSTUNREACH), errors.Is(err, os.ErrDeadlineExceeded):
		return &SemConexao{"Não foi possível conectar na SEFAZ.", false}
	}
	var op *net.OpError
	if errors.As(err, &op) {
		return &SemConexao{"Não foi possível conectar na SEFAZ.", conectou && op.Op != "dial"}
	}
	return erro("Erro de comunicação com a SEFAZ: %v", err)
}

type chaveCliente struct {
	c *Cert
	r *x509.CertPool
}

var clientes = map[chaveCliente]*http.Client{}

// clienteSefaz reaproveita a conexão com a SEFAZ (como o navegador faz) para o mesmo certificado.
func clienteSefaz(c *Cert, raizes *x509.CertPool) *http.Client {
	if cl, ok := clientes[chaveCliente{c, raizes}]; ok {
		return cl
	}
	cadeia := make([][]byte, len(c.Cadeia))
	for i, x := range c.Cadeia {
		cadeia[i] = x.Raw
	}
	cfg := &tls.Config{
		MinVersion:   tls.VersionTLS12,
		RootCAs:      raizes,
		Certificates: []tls.Certificate{{Certificate: cadeia, PrivateKey: c.Chave, Leaf: c.Cadeia[0]}},
		// alguns servidores da SEFAZ pedem o certificado do cliente renegociando a conexão
		Renegotiation: tls.RenegotiateFreelyAsClient,
	}
	tr := &http.Transport{
		Proxy:               http.ProxyFromEnvironment,
		DialContext:         (&net.Dialer{Timeout: 15 * time.Second, KeepAlive: 30 * time.Second}).DialContext,
		TLSClientConfig:     cfg,
		TLSHandshakeTimeout: 15 * time.Second,
		IdleConnTimeout:     60 * time.Second,
		ForceAttemptHTTP2:   false,
	}
	cl := &http.Client{Transport: tr}
	for k, v := range clientes { // um certificado por vez
		v.CloseIdleConnections()
		delete(clientes, k)
	}
	clientes[chaveCliente{c, raizes}] = cl
	return cl
}

// Raizes junta as autoridades do sistema com as da ICP-Brasil (que a SEFAZ usa).
func Raizes(pems [][]byte) *x509.CertPool {
	p, err := x509.SystemCertPool()
	if err != nil || p == nil {
		p = x509.NewCertPool()
	}
	for _, b := range pems {
		p.AppendCertsFromPEM(b)
		if c, err := x509.ParseCertificate(b); err == nil { // .crt em DER
			p.AddCert(c)
		}
	}
	return p
}

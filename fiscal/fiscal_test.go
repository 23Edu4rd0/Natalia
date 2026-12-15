package fiscal

import (
	"crypto/tls"
	"crypto/x509"
	"encoding/asn1"
	"errors"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

// Test certificate shaped like ICP-Brasil ones (CNPJ in otherName 2.16.76.1.3.3).
func makeCerts(t *testing.T) string {
	if _, err := exec.LookPath("openssl"); err != nil {
		t.Skip("openssl not installed")
	}
	d := t.TempDir()
	cfg := `[req]
distinguished_name=dn
prompt=no
x509_extensions=ext
[dn]
CN=LOJA TESTE LTDA:12345678000195
O=ICP-Brasil
[ext]
subjectAltName=otherName:2.16.76.1.3.3;PRINTABLESTRING:12345678000195,otherName:2.16.76.1.3.4;PRINTABLESTRING:0101199012345678901000000000000000000000000000
`
	os.WriteFile(filepath.Join(d, "c.cnf"), []byte(cfg), 0o600)
	run(t, d, "openssl", "req", "-x509", "-newkey", "rsa:2048", "-nodes", "-keyout", "k.pem", "-out", "c.pem", "-days", "365", "-config", "c.cnf")
	run(t, d, "openssl", "req", "-x509", "-newkey", "rsa:2048", "-nodes", "-keyout", "ca.key", "-out", "ca.pem", "-days", "365", "-subj", "/CN=AC Teste")
	return d
}

func run(t *testing.T, d string, a ...string) {
	c := exec.Command(a[0], a[1:]...)
	c.Dir = d
	if out, err := c.CombinedOutput(); err != nil {
		t.Fatalf("%v: %v\n%s", a, err, out)
	}
}

func pfx(t *testing.T, d, name, password string, extra ...string) []byte {
	a := append([]string{"openssl", "pkcs12", "-export", "-inkey", "k.pem", "-in", "c.pem", "-certfile", "ca.pem", "-out", name, "-passout", "pass:" + password}, extra...)
	run(t, d, a...)
	b, _ := os.ReadFile(filepath.Join(d, name))
	return b
}

func TestPfxFormats(t *testing.T) {
	d := makeCerts(t)
	cases := []struct {
		name, password string
		extra          []string
	}{
		{"aes.pfx", "Senha@123ção", nil},
		{"legado.pfx", "1234", []string{"-legacy"}},
		{"3des.pfx", "1234", []string{"-keypbe", "PBE-SHA1-3DES", "-certpbe", "PBE-SHA1-3DES", "-macalg", "sha1"}},
		{"rc2128.pfx", "1234", []string{"-legacy", "-certpbe", "PBE-SHA1-RC2-128"}},
		{"aes128.pfx", "1234", []string{"-keypbe", "AES-128-CBC", "-certpbe", "AES-128-CBC", "-macalg", "sha512"}},
		{"aberto.pfx", "1234", []string{"-keypbe", "NONE", "-certpbe", "NONE"}},
		{"vazia.pfx", "", nil},
		{"vazia-legado.pfx", "", []string{"-legacy"}},
	}
	for _, c := range cases {
		b := pfx(t, d, c.name, c.password, c.extra...)
		ct, err := OpenCert(b, c.password)
		if err != nil {
			t.Errorf("%s: %v", c.name, err)
			continue
		}
		if ct.Holder != "LOJA TESTE LTDA" || ct.CNPJ != "12345678000195" || len(ct.Chain) != 2 || ct.Chain[0].Subject.CommonName != "LOJA TESTE LTDA:12345678000195" {
			t.Errorf("%s: wrong data %q %q %d", c.name, ct.Holder, ct.CNPJ, len(ct.Chain))
		}
		if time.UnixMilli(ct.ValidUntil).Before(time.Now().Add(300 * 24 * time.Hour)) {
			t.Errorf("%s: valid until %v", c.name, ct.ValidUntil)
		}
		if c.password != "" {
			if _, err := OpenCert(b, c.password+"x"); err == nil || !strings.Contains(err.Error(), "senha está errada") {
				t.Errorf("%s: wrong password accepted: %v", c.name, err)
			}
		}
	}
	if _, err := OpenCert([]byte("não é pfx"), "1"); err == nil || !strings.Contains(err.Error(), "não é um certificado") {
		t.Errorf("garbage: %v", err)
	}
	// certificate without its private key
	run(t, d, "openssl", "pkcs12", "-export", "-nokeys", "-in", "c.pem", "-out", "nokey.pfx", "-passout", "pass:1")
	b, _ := os.ReadFile(filepath.Join(d, "nokey.pfx"))
	if _, err := OpenCert(b, "1"); err == nil || !strings.Contains(err.Error(), "chave privada") {
		t.Errorf("no key: %v", err)
	}
}

// Java and some CAs write BER: indefinite lengths and chunked strings.
func TestPfxBER(t *testing.T) {
	d := makeCerts(t)
	der := pfx(t, d, "a.pfx", "1234", "-legacy")
	var pdu struct {
		Version  int
		AuthSafe struct {
			Type    asn1.ObjectIdentifier
			Content asn1.RawValue `asn1:"tag:0,explicit"`
		}
		Mac asn1.RawValue
	}
	if _, err := asn1.Unmarshal(der, &pdu); err != nil {
		t.Fatal(err)
	}
	var octets []byte
	asn1.Unmarshal(pdu.AuthSafe.Content.Bytes, &octets)
	chunks := []byte{0x24, 0x80}
	for i := 0; i < len(octets); i += 100 {
		f := min(i+100, len(octets))
		chunks = append(chunks, berNode{[]byte{4}, octets[i:f]}.der()...)
	}
	chunks = append(chunks, 0, 0)
	oid, _ := asn1.Marshal(pdu.AuthSafe.Type)
	ver, _ := asn1.Marshal(pdu.Version)
	ci := append([]byte{0x30, 0x80}, oid...)
	ci = append(ci, 0xa0, 0x80)
	ci = append(ci, chunks...)
	ci = append(ci, 0, 0, 0, 0)
	ber := append([]byte{0x30, 0x80}, ver...)
	ber = append(ber, ci...)
	ber = append(ber, pdu.Mac.FullBytes...)
	ber = append(ber, 0, 0)
	if _, err := OpenCert(ber, "1234"); err != nil {
		t.Fatal(err)
	}
}

func TestSign(t *testing.T) {
	d := makeCerts(t)
	c, err := OpenCert(pfx(t, d, "a.pfx", "1"), "1")
	if err != nil {
		t.Fatal(err)
	}
	xml := `<NFe xmlns="http://www.portalfiscal.inf.br/nfe"><infNFe Id="NFe123" versao="4.00"><ide><cUF>35</cUF></ide></infNFe></NFe>`
	s, digest, err := Sign(xml, "infNFe", c)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.HasPrefix(s, `<NFe xmlns="http://www.portalfiscal.inf.br/nfe"><infNFe Id="NFe123" versao="4.00"><ide><cUF>35</cUF></ide></infNFe><Signature xmlns="http://www.w3.org/2000/09/xmldsig#"><SignedInfo>`) || !strings.HasSuffix(s, `</X509Certificate></X509Data></KeyInfo></Signature></NFe>`) || !strings.Contains(s, "<DigestValue>"+digest+"</DigestValue>") {
		t.Fatal(s)
	}
	if _, _, err := Sign(xml, "infEvento", c); err == nil {
		t.Fatal("accepted a missing tag")
	}
}

func TestSend(t *testing.T) {
	t.Setenv("NO_PROXY", "*") // the DNS case must resolve locally, not through a machine proxy
	d := makeCerts(t)
	c, err := OpenCert(pfx(t, d, "a.pfx", "1"), "1")
	if err != nil {
		t.Fatal(err)
	}
	var received string
	srv := httptest.NewUnstartedServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if len(r.TLS.PeerCertificates) == 0 || r.TLS.PeerCertificates[0].Subject.CommonName != "LOJA TESTE LTDA:12345678000195" {
			w.WriteHeader(403)
			return
		}
		if r.URL.Path == "/slow" {
			time.Sleep(2 * time.Second)
		}
		if r.URL.Path == "/error" {
			w.WriteHeader(500)
			w.Write([]byte(`<soap:Envelope><soap:Body><soap:Fault><soap:Reason><soap:Text xml:lang="pt">Falha interna</soap:Text></soap:Reason></soap:Fault></soap:Body></soap:Envelope>`))
			return
		}
		b := make([]byte, r.ContentLength)
		r.Body.Read(b)
		received = r.Header.Get("Content-Type") + "|" + string(b)
		w.Write([]byte(`<?xml version="1.0"?><soap12:Envelope><soap12:Body><nfeResultMsg xmlns="x"><retConsStatServ><cStat>107</cStat></retConsStatServ></nfeResultMsg></soap12:Body></soap12:Envelope>`))
	}))
	srv.TLS = &tls.Config{ClientAuth: tls.RequireAnyClientCert}
	srv.StartTLS()
	defer srv.Close()
	roots := x509.NewCertPool()
	roots.AddCert(srv.Certificate())
	r, err := Send(c, roots, srv.URL+"/ws", "NFeStatusServico4", "nfeStatusServicoNF", "<consStatServ/>", 5*time.Second)
	if err != nil || r != "<retConsStatServ><cStat>107</cStat></retConsStatServ>" {
		t.Fatalf("%q %v", r, err)
	}
	if !strings.Contains(received, `action="http://www.portalfiscal.inf.br/nfe/wsdl/NFeStatusServico4/nfeStatusServicoNF"`) || !strings.Contains(received, `<nfeDadosMsg xmlns="http://www.portalfiscal.inf.br/nfe/wsdl/NFeStatusServico4"><consStatServ/></nfeDadosMsg>`) {
		t.Fatal(received)
	}
	// slow answer: the request may have arrived
	_, err = Send(c, roots, srv.URL+"/slow", "s", "m", "<x/>", 500*time.Millisecond)
	var off *Offline
	if !errors.As(err, &off) || !off.Maybe || !strings.Contains(off.Msg, "demorou") {
		t.Fatalf("slow: %#v", err)
	}
	// SEFAZ fault
	_, err = Send(c, roots, srv.URL+"/error", "s", "m", "<x/>", 5*time.Second)
	var fe *Error
	if !errors.As(err, &fe) || fe.Msg != "A SEFAZ respondeu com erro 500: Falha interna." {
		t.Fatalf("fault: %#v", err)
	}
	// untrusted server
	_, err = Send(c, x509.NewCertPool(), srv.URL+"/ws", "s", "m", "<x/>", 5*time.Second)
	if !errors.As(err, &fe) || !strings.Contains(fe.Msg, "conexão segura") {
		t.Fatalf("roots: %#v", err)
	}
	// nobody listening
	_, err = Send(c, roots, "https://127.0.0.1:1/ws", "s", "m", "<x/>", 5*time.Second)
	if !errors.As(err, &off) || off.Maybe {
		t.Fatalf("refused: %#v", err)
	}
	// invalid address
	if _, err = Send(c, roots, "http://x/ws", "s", "m", "<x/>", time.Second); !errors.As(err, &fe) {
		t.Fatalf("http: %#v", err)
	}
	_, err = Send(c, roots, "https://nao-existe.invalid/ws", "s", "m", "<x/>", 5*time.Second)
	if !errors.As(err, &off) || off.Maybe {
		t.Fatalf("dns: %#v", err)
	}
}

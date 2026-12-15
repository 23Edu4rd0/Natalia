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

// certificado de teste no formato da ICP-Brasil (CNPJ no "outro nome" 2.16.76.1.3.3)
func gerar(t *testing.T) string {
	if _, err := exec.LookPath("openssl"); err != nil {
		t.Skip("sem openssl")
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

func pfx(t *testing.T, d, nome, senha string, extra ...string) []byte {
	a := append([]string{"openssl", "pkcs12", "-export", "-inkey", "k.pem", "-in", "c.pem", "-certfile", "ca.pem", "-out", nome, "-passout", "pass:" + senha}, extra...)
	run(t, d, a...)
	b, _ := os.ReadFile(filepath.Join(d, nome))
	return b
}

func TestFormatosDePfx(t *testing.T) {
	d := gerar(t)
	casos := []struct {
		nome, senha string
		extra       []string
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
	for _, c := range casos {
		b := pfx(t, d, c.nome, c.senha, c.extra...)
		ct, err := AbrirCert(b, c.senha)
		if err != nil {
			t.Errorf("%s: %v", c.nome, err)
			continue
		}
		if ct.Titular != "LOJA TESTE LTDA" || ct.CNPJ != "12345678000195" || len(ct.Cadeia) != 2 || ct.Cadeia[0].Subject.CommonName != "LOJA TESTE LTDA:12345678000195" {
			t.Errorf("%s: dados errados %q %q %d", c.nome, ct.Titular, ct.CNPJ, len(ct.Cadeia))
		}
		if time.UnixMilli(ct.Validade).Before(time.Now().Add(300 * 24 * time.Hour)) {
			t.Errorf("%s: validade %v", c.nome, ct.Validade)
		}
		if c.senha != "" {
			if _, err := AbrirCert(b, c.senha+"x"); err == nil || !strings.Contains(err.Error(), "senha está errada") {
				t.Errorf("%s: senha errada aceita: %v", c.nome, err)
			}
		}
	}
	if _, err := AbrirCert([]byte("não é pfx"), "1"); err == nil || !strings.Contains(err.Error(), "não é um certificado") {
		t.Errorf("lixo: %v", err)
	}
	// só o certificado, sem a chave
	run(t, d, "openssl", "pkcs12", "-export", "-nokeys", "-in", "c.pem", "-out", "sochave.pfx", "-passout", "pass:1")
	b, _ := os.ReadFile(filepath.Join(d, "sochave.pfx"))
	if _, err := AbrirCert(b, "1"); err == nil || !strings.Contains(err.Error(), "chave privada") {
		t.Errorf("sem chave: %v", err)
	}
}

// .pfx em BER (tamanho indefinido e texto em pedaços), como o Java e algumas certificadoras gravam
func TestPfxEmBER(t *testing.T) {
	d := gerar(t)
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
	var octetos []byte
	asn1.Unmarshal(pdu.AuthSafe.Content.Bytes, &octetos)
	pedacos := []byte{0x24, 0x80}
	for i := 0; i < len(octetos); i += 100 {
		f := min(i+100, len(octetos))
		pedacos = append(pedacos, berEl{[]byte{4}, octetos[i:f]}.der()...)
	}
	pedacos = append(pedacos, 0, 0)
	oid, _ := asn1.Marshal(pdu.AuthSafe.Type)
	ver, _ := asn1.Marshal(pdu.Version)
	ci := append([]byte{0x30, 0x80}, oid...)
	ci = append(ci, 0xa0, 0x80)
	ci = append(ci, pedacos...)
	ci = append(ci, 0, 0, 0, 0)
	ber := append([]byte{0x30, 0x80}, ver...)
	ber = append(ber, ci...)
	ber = append(ber, pdu.Mac.FullBytes...)
	ber = append(ber, 0, 0)
	if _, err := AbrirCert(ber, "1234"); err != nil {
		t.Fatal(err)
	}
}

func TestAssinar(t *testing.T) {
	d := gerar(t)
	c, err := AbrirCert(pfx(t, d, "a.pfx", "1"), "1")
	if err != nil {
		t.Fatal(err)
	}
	xml := `<NFe xmlns="http://www.portalfiscal.inf.br/nfe"><infNFe Id="NFe123" versao="4.00"><ide><cUF>35</cUF></ide></infNFe></NFe>`
	s, dig, err := Assinar(xml, "infNFe", c)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.HasPrefix(s, `<NFe xmlns="http://www.portalfiscal.inf.br/nfe"><infNFe Id="NFe123" versao="4.00"><ide><cUF>35</cUF></ide></infNFe><Signature xmlns="http://www.w3.org/2000/09/xmldsig#"><SignedInfo>`) || !strings.HasSuffix(s, `</X509Certificate></X509Data></KeyInfo></Signature></NFe>`) || !strings.Contains(s, "<DigestValue>"+dig+"</DigestValue>") {
		t.Fatal(s)
	}
	if _, _, err := Assinar(xml, "infEvento", c); err == nil {
		t.Fatal("aceitou tag que não existe")
	}
}

func TestEnviar(t *testing.T) {
	t.Setenv("NO_PROXY", "*") // o teste de DNS precisa resolver o nome aqui, sem o proxy da máquina
	d := gerar(t)
	c, err := AbrirCert(pfx(t, d, "a.pfx", "1"), "1")
	if err != nil {
		t.Fatal(err)
	}
	var recebido string
	srv := httptest.NewUnstartedServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if len(r.TLS.PeerCertificates) == 0 || r.TLS.PeerCertificates[0].Subject.CommonName != "LOJA TESTE LTDA:12345678000195" {
			w.WriteHeader(403)
			return
		}
		if r.URL.Path == "/lento" {
			time.Sleep(2 * time.Second)
		}
		if r.URL.Path == "/erro" {
			w.WriteHeader(500)
			w.Write([]byte(`<soap:Envelope><soap:Body><soap:Fault><soap:Reason><soap:Text xml:lang="pt">Falha interna</soap:Text></soap:Reason></soap:Fault></soap:Body></soap:Envelope>`))
			return
		}
		b := make([]byte, r.ContentLength)
		r.Body.Read(b)
		recebido = r.Header.Get("Content-Type") + "|" + string(b)
		w.Write([]byte(`<?xml version="1.0"?><soap12:Envelope><soap12:Body><nfeResultMsg xmlns="x"><retConsStatServ><cStat>107</cStat></retConsStatServ></nfeResultMsg></soap12:Body></soap12:Envelope>`))
	}))
	srv.TLS = &tls.Config{ClientAuth: tls.RequireAnyClientCert}
	srv.StartTLS()
	defer srv.Close()
	raizes := x509.NewCertPool()
	raizes.AddCert(srv.Certificate())
	r, err := Enviar(c, raizes, srv.URL+"/ws", "NFeStatusServico4", "nfeStatusServicoNF", "<consStatServ/>", 5*time.Second)
	if err != nil || r != "<retConsStatServ><cStat>107</cStat></retConsStatServ>" {
		t.Fatalf("%q %v", r, err)
	}
	if !strings.Contains(recebido, `action="http://www.portalfiscal.inf.br/nfe/wsdl/NFeStatusServico4/nfeStatusServicoNF"`) || !strings.Contains(recebido, `<nfeDadosMsg xmlns="http://www.portalfiscal.inf.br/nfe/wsdl/NFeStatusServico4"><consStatServ/></nfeDadosMsg>`) {
		t.Fatal(recebido)
	}
	// resposta demorada: pode ter chegado ("talvez")
	_, err = Enviar(c, raizes, srv.URL+"/lento", "s", "m", "<x/>", 500*time.Millisecond)
	var sc *SemConexao
	if !errors.As(err, &sc) || !sc.Talvez || !strings.Contains(sc.Msg, "demorou") {
		t.Fatalf("lento: %#v", err)
	}
	// erro da SEFAZ
	_, err = Enviar(c, raizes, srv.URL+"/erro", "s", "m", "<x/>", 5*time.Second)
	var fe *Erro
	if !errors.As(err, &fe) || fe.Msg != "A SEFAZ respondeu com erro 500: Falha interna." {
		t.Fatalf("erro: %#v", err)
	}
	// servidor que não é confiável
	_, err = Enviar(c, x509.NewCertPool(), srv.URL+"/ws", "s", "m", "<x/>", 5*time.Second)
	if !errors.As(err, &fe) || !strings.Contains(fe.Msg, "conexão segura") {
		t.Fatalf("raiz: %#v", err)
	}
	// ninguém escutando
	_, err = Enviar(c, raizes, "https://127.0.0.1:1/ws", "s", "m", "<x/>", 5*time.Second)
	if !errors.As(err, &sc) || sc.Talvez {
		t.Fatalf("recusado: %#v", err)
	}
	// endereço inválido
	if _, err = Enviar(c, raizes, "http://x/ws", "s", "m", "<x/>", time.Second); !errors.As(err, &fe) {
		t.Fatalf("http: %#v", err)
	}
	_, err = Enviar(c, raizes, "https://nao-existe.invalid/ws", "s", "m", "<x/>", 5*time.Second)
	if !errors.As(err, &sc) || sc.Talvez {
		t.Fatalf("dns: %#v", err)
	}
}

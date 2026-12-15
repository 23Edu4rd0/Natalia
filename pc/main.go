// App de computador (Linux e Windows) da Natália Modas, nativo em Go: o mesmo app do celular,
// mostrado pelo navegador embutido do próprio sistema (WebKitGTK no Linux, WebView2 no Windows),
// com a mesma ponte "Android" (arquivos, backup automático, impressão e nota fiscal com certificado A1).
package main

import (
	"crypto/x509"
	"embed"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"net"
	"net/http"
	"os"
	"path"
	"path/filepath"
	"regexp"
	"sort"
	"strings"
	"sync"
	"time"

	"natalia/pc/fiscal"
	"natalia/pc/webview"
)

//go:generate echo "rode ../linux/build.sh ou ../windows/build.sh: eles copiam a pasta web para embutido/"

//go:embed all:embutido
var embutido embed.FS

const (
	versao = "8.1"
	porta  = "47815" // fixa: o navegador guarda os dados por endereço, então ele não pode mudar
	titulo = "Natália Modas"
)

var (
	janela      webview.WebView
	pronto      = make(chan struct{})
	ganchoTeste func(webview.WebView) // só nos testes automáticos (go build -tags teste)
)

func main() {
	prepararSistema()
	ln, err := net.Listen("tcp", "127.0.0.1:"+porta)
	if err != nil {
		if jaAberto() {
			return // o que já estava aberto vem para a frente
		}
		aviso("Não foi possível abrir o programa: a porta " + porta + " do computador está ocupada por outro programa.")
		os.Exit(1)
	}
	go servir(ln)

	janela = webview.New(os.Getenv("NATALIA_DEBUG") == "1")
	if janela == nil {
		semNavegador()
		os.Exit(1)
	}
	defer janela.Destroy()
	janela.SetTitle(titulo)
	janela.SetSize(380, 560, webview.HintMin)
	janela.SetSize(1100, 820, webview.HintNone)
	prepararJanela(janela)
	ligarPonte(janela)
	if ganchoTeste != nil {
		ganchoTeste(janela)
	}
	janela.Navigate("http://127.0.0.1:" + porta + "/index.html")
	close(pronto)
	janela.Run()
}

// ---------- servidor local com os arquivos do app ----------

func servir(ln net.Listener) {
	web, _ := fs.Sub(embutido, "embutido/web")
	arquivos := http.FileServer(http.FS(web))
	host := "127.0.0.1:" + porta
	http.Serve(ln, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Host != host { // só o próprio app (protege contra páginas de fora fingindo ser ele)
			http.Error(w, "", http.StatusForbidden)
			return
		}
		if r.URL.Path == "/__natalia" {
			io.WriteString(w, "natalia-modas")
			go func() { <-pronto; naJanela(func() { trazerParaFrente(janela) }) }()
			return
		}
		switch path.Ext(r.URL.Path) {
		case ".woff2":
			w.Header().Set("Content-Type", "font/woff2")
		case ".wasm":
			w.Header().Set("Content-Type", "application/wasm")
		case ".js":
			w.Header().Set("Content-Type", "text/javascript; charset=utf-8")
		}
		w.Header().Set("Cache-Control", "no-cache")
		arquivos.ServeHTTP(w, r)
	}))
}

func jaAberto() bool {
	c := http.Client{Timeout: 3 * time.Second}
	r, err := c.Get("http://127.0.0.1:" + porta + "/__natalia")
	if err != nil {
		return false
	}
	defer r.Body.Close()
	b, _ := io.ReadAll(io.LimitReader(r.Body, 64))
	return string(b) == "natalia-modas"
}

// naJanela roda f na linha da janela e espera terminar (diálogos precisam disso).
func naJanela(f func()) {
	feito := make(chan struct{})
	janela.Dispatch(func() { defer close(feito); f() })
	<-feito
}

func js(codigo string) { janela.Dispatch(func() { janela.Eval(codigo) }) }

// ---------- pastas ----------

func pastaDados(sub ...string) string {
	base, err := os.UserConfigDir()
	if err != nil {
		base = os.TempDir()
	}
	d := filepath.Join(append([]string{base, "natalia-modas"}, sub...)...)
	os.MkdirAll(d, 0o700)
	return d
}

func documentos(sub ...string) string {
	d := filepath.Join(append([]string{pastaDocumentos(), "Natalia Modas"}, sub...)...)
	os.MkdirAll(d, 0o755)
	return d
}

// ---------- ponte "Android" (a mesma do celular) ----------

const ponteJS = `(function(){
if (window.Android) return;
const s = (x) => x == null ? "" : String(x);
window.Android = {
  pc: true,
  salvar: (nome, texto) => { __nm_salvar(s(nome), s(texto)); },
  abrir: (url) => { __nm_abrir(s(url)); },
  backupAuto: (nome, texto) => { __nm_backup(s(nome), s(texto)); },
  imprimir: () => window.print(),
  tema: (escuro) => { __nm_tema(!!escuro); },
  // a resposta volta por window.__fx(id, ok, resultado), igual ao Android
  fiscal: (id, op, json) => { __nm_fiscal(Number(id), s(op), s(json)); },
};
// atalhos de computador: zoom, tela cheia e recarregar
const Z = "natalia-zoom";
const zoom = (z) => { z = Math.min(2, Math.max(0.6, Math.round(z * 10) / 10)); document.documentElement.style.zoom = z === 1 ? "" : z; try { localStorage.setItem(Z, z); } catch (e) {} };
addEventListener("DOMContentLoaded", () => { try { const z = +localStorage.getItem(Z); if (z && z !== 1) zoom(z); } catch (e) {} });
addEventListener("keydown", (e) => {
  const k = e.key.toLowerCase(), atual = () => +(document.documentElement.style.zoom || 1);
  if (k === "f11") { e.preventDefault(); document.fullscreenElement ? document.exitFullscreen() : document.documentElement.requestFullscreen().catch(() => {}); }
  else if (e.ctrlKey && (k === "=" || k === "+")) { e.preventDefault(); zoom(atual() + 0.1); }
  else if (e.ctrlKey && k === "-") { e.preventDefault(); zoom(atual() - 0.1); }
  else if (e.ctrlKey && k === "0") { e.preventDefault(); zoom(1); }
  else if ((e.ctrlKey && k === "r") || k === "f5") { e.preventDefault(); location.reload(); }
}, true);
})();`

var (
	reBackup  = regexp.MustCompile(`^natalia-backup-[0-9-]+\.json$`)
	reXml     = regexp.MustCompile(`^[0-9]{4}-[0-9]{2}/[A-Za-z0-9-]+\.xml$`)
	reArquivo = regexp.MustCompile(`^[A-Za-z0-9._-]+$`)
	reLink    = regexp.MustCompile(`^(https?|mailto|tel):`)
)

func ligarPonte(w webview.WebView) {
	w.Init(ponteJS)
	w.Bind("__nm_salvar", func(nome, texto string) {
		go func() {
			n := filepath.Base(strings.ReplaceAll(nome, "\\", "/"))
			if n == "." || n == "/" || n == "" {
				n = "arquivo"
			}
			if f := escolherOndeSalvar(n); f != "" {
				if err := os.WriteFile(f, []byte(texto), 0o644); err != nil {
					avisoNoApp("Não foi possível salvar: " + err.Error())
				}
			}
		}()
	})
	w.Bind("__nm_abrir", func(u string) {
		if reLink.MatchString(u) {
			abrirExterno(u)
		}
	})
	w.Bind("__nm_backup", func(nome, texto string) {
		go backupAuto(nome, texto)
	})
	w.Bind("__nm_tema", func(escuro bool) { temaEscuro(w, escuro) })
	w.Bind("__nm_fiscal", func(id float64, op, dados string) {
		filaFiscal <- pedido{id, op, dados}
	})
	go trabalharFiscal()
}

func avisoNoApp(msg string) {
	b, _ := json.Marshal(msg)
	js("try{toast(" + string(b) + ")}catch(e){alert(" + string(b) + ")}")
}

// backup automático: um arquivo por dia em Documentos/Natalia Modas/backups, guarda os 60 últimos
func backupAuto(nome, texto string) {
	n := filepath.Base(nome)
	if !reBackup.MatchString(n) {
		return
	}
	p := documentos("backups")
	if os.WriteFile(filepath.Join(p, n), []byte(texto), 0o644) != nil {
		return // backup automático é melhor esforço; o app continua funcionando
	}
	var todos []string
	ents, _ := os.ReadDir(p)
	for _, e := range ents {
		if strings.HasPrefix(e.Name(), "natalia-backup-") && strings.HasSuffix(e.Name(), ".json") {
			todos = append(todos, e.Name())
		}
	}
	sort.Strings(todos)
	for len(todos) > 60 {
		os.Remove(filepath.Join(p, todos[0]))
		todos = todos[1:]
	}
}

// ---------- nota fiscal: as mesmas operações do app Android (Principal.kt) ----------

type pedido struct {
	id        float64
	op, dados string
}

var (
	filaFiscal = make(chan pedido, 64)
	certAtual  *fiscal.Cert
	raizesUma  sync.Once
	raizesPool *x509.CertPool
)

// raizes: autoridades do sistema + ICP-Brasil (vão dentro do programa)
func raizes() *x509.CertPool {
	raizesUma.Do(func() {
		var pems [][]byte
		ents, _ := fs.ReadDir(embutido, "embutido/icp")
		for _, e := range ents {
			if b, err := embutido.ReadFile("embutido/icp/" + e.Name()); err == nil {
				pems = append(pems, b)
			}
		}
		raizesPool = fiscal.Raizes(pems)
	})
	return raizesPool
}

func b64(s string) ([]byte, error) { return base64.StdEncoding.DecodeString(s) }

func trabalharFiscal() { // uma operação de cada vez, como no Android
	for p := range filaFiscal {
		r, err := operacaoFiscal(p.op, p.dados)
		ok, res := true, any(r)
		if err != nil {
			ok = false
			var sc *fiscal.SemConexao
			var fe *fiscal.Erro
			switch {
			case errors.As(err, &sc):
				res = map[string]any{"msg": sc.Msg, "semConexao": true, "talvez": sc.Talvez}
			case errors.As(err, &fe):
				res = map[string]any{"msg": fe.Msg}
			default:
				res = map[string]any{"msg": "Erro: " + err.Error()}
			}
		}
		b, _ := json.Marshal(res)
		js(fmt.Sprintf("window.__fx&&__fx(%v,%v,%s)", int64(p.id), ok, b))
	}
}

func arqFiscal(n string) string { return filepath.Join(pastaDados("fiscal"), n) }

func cert() (*fiscal.Cert, error) {
	if certAtual != nil {
		return certAtual, nil
	}
	pfx, e1 := os.ReadFile(arqFiscal("cert.pfx"))
	senha, e2 := os.ReadFile(arqFiscal("senha.bin"))
	if e1 != nil || e2 != nil {
		return nil, &fiscal.Erro{Msg: "Cadastre o certificado digital A1 em Ajustes › Nota fiscal."}
	}
	s, err := decifrar(senha)
	if err != nil {
		return nil, &fiscal.Erro{Msg: "A senha do certificado guardada não pôde ser lida neste computador. Cadastre o certificado de novo em Ajustes › Nota fiscal."}
	}
	c, err := fiscal.AbrirCert(pfx, s)
	if err != nil {
		return nil, err
	}
	certAtual = c
	return c, nil
}

func info(c *fiscal.Cert) map[string]any {
	return map[string]any{"titular": c.Titular, "cnpj": c.CNPJ, "validade": c.Validade}
}

func operacaoFiscal(op, dados string) (any, error) {
	var d map[string]any
	if err := json.Unmarshal([]byte(dados), &d); err != nil && dados != "" {
		return nil, &fiscal.Erro{Msg: "Pedido inválido."}
	}
	txt := func(k string) string {
		switch v := d[k].(type) {
		case string:
			return v
		case float64:
			return fmt.Sprint(v)
		}
		return ""
	}
	switch op {
	case "certSalvar":
		b, err := b64(txt("pfx"))
		if err != nil {
			return nil, &fiscal.Erro{Msg: "Este arquivo não é um certificado digital A1 válido."}
		}
		c, err := fiscal.AbrirCert(b, txt("senha"))
		if err != nil {
			return nil, err
		}
		cif, err := cifrar(txt("senha"))
		if err != nil {
			return nil, &fiscal.Erro{Msg: "Não foi possível guardar a senha do certificado: " + err.Error()}
		}
		if err := os.WriteFile(arqFiscal("cert.pfx"), b, 0o600); err != nil {
			return nil, err
		}
		if err := os.WriteFile(arqFiscal("senha.bin"), cif, 0o600); err != nil {
			return nil, err
		}
		certAtual = c
		return info(c), nil
	case "certInfo":
		if _, err := os.Stat(arqFiscal("cert.pfx")); err != nil {
			return nil, nil
		}
		c, err := cert()
		if err != nil {
			return nil, nil
		}
		return info(c), nil
	case "certApagar":
		os.Remove(arqFiscal("cert.pfx"))
		os.Remove(arqFiscal("senha.bin"))
		certAtual = nil
		return map[string]any{}, nil
	case "assinar":
		c, err := cert()
		if err != nil {
			return nil, err
		}
		x, dig, err := fiscal.Assinar(txt("xml"), txt("tag"), c)
		if err != nil {
			return nil, err
		}
		return map[string]any{"xml": x, "digest": dig}, nil
	case "assinarTexto":
		c, err := cert()
		if err != nil {
			return nil, err
		}
		s, err := fiscal.AssinarTexto(txt("texto"), c)
		if err != nil {
			return nil, err
		}
		return map[string]any{"sig": s}, nil
	case "soap":
		c, err := cert()
		if err != nil {
			return nil, err
		}
		tempo := 30 * time.Second
		if t, ok := d["tempo"].(float64); ok && t > 0 {
			tempo = time.Duration(t) * time.Millisecond
		}
		x, err := fiscal.Enviar(c, raizes(), txt("url"), txt("servico"), txt("metodo"), txt("corpo"), tempo)
		if err != nil {
			return nil, err
		}
		return map[string]any{"xml": x}, nil
	case "salvarXml":
		nome := txt("nome")
		if !reXml.MatchString(nome) {
			return nil, &fiscal.Erro{Msg: "Nome de arquivo inválido."}
		}
		p := strings.SplitN(nome, "/", 2)
		if err := os.WriteFile(filepath.Join(documentos("notas", p[0]), p[1]), []byte(txt("xml")), 0o644); err != nil {
			return nil, err
		}
		return map[string]any{}, nil
	case "compartilhar":
		// no computador, "enviar" = salvar o arquivo onde a pessoa escolher (para anexar no e-mail/WhatsApp Web)
		nome := txt("nome")
		if !reArquivo.MatchString(nome) {
			return nil, &fiscal.Erro{Msg: "Nome de arquivo inválido."}
		}
		b, err := b64(txt("b64"))
		if err != nil {
			return nil, &fiscal.Erro{Msg: "Arquivo inválido."}
		}
		if f := escolherOndeSalvar(nome); f != "" {
			if err := os.WriteFile(f, b, 0o644); err != nil {
				return nil, err
			}
			mostrarNaPasta(f)
		}
		return map[string]any{}, nil
	}
	return nil, &fiscal.Erro{Msg: "Operação desconhecida: " + op}
}

// Desktop app (Linux and Windows): the same web app shown in the system webview (WebKitGTK, WebView2),
// with the same "Android" bridge the phone app exposes.
package main

import (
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
	"time"

	"natalia/desktop/webview"
	"natalia/fiscal"
)

//go:generate echo "run ../linux/build.sh or ../windows/build.sh: they copy web/ into bundle/"

//go:embed all:bundle
var bundle embed.FS

const (
	version = "9.0"
	// Fixed because the webview keys localStorage and IndexedDB by origin; a new port would look like an empty store.
	port  = "47815"
	title = "Natália Modas"
)

var (
	window   webview.WebView
	ready    = make(chan struct{})
	testHook func(webview.WebView) // set only by builds with -tags selftest
)

func main() {
	setupSystem()
	ln, err := net.Listen("tcp", "127.0.0.1:"+port)
	if err != nil {
		if alreadyRunning() {
			return
		}
		alert("Não foi possível abrir o programa: a porta " + port + " do computador está ocupada por outro programa.")
		os.Exit(1)
	}
	go serve(ln)

	window = webview.New(os.Getenv("NATALIA_DEBUG") == "1")
	if window == nil {
		noWebview()
		os.Exit(1)
	}
	defer window.Destroy()
	window.SetTitle(title)
	window.SetSize(380, 560, webview.HintMin)
	window.SetSize(1100, 820, webview.HintNone)
	setupWindow(window)
	bindBridge(window)
	if testHook != nil {
		testHook(window)
	}
	window.Navigate("http://127.0.0.1:" + port + "/index.html")
	close(ready)
	window.Run()
}

// ---------- local file server ----------

func serve(ln net.Listener) {
	web, _ := fs.Sub(bundle, "bundle/web")
	files := http.FileServer(http.FS(web))
	host := "127.0.0.1:" + port
	http.Serve(ln, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		// DNS rebinding: another site resolving to 127.0.0.1 would otherwise read the app's pages.
		if r.Host != host {
			http.Error(w, "", http.StatusForbidden)
			return
		}
		if r.URL.Path == "/__natalia" {
			io.WriteString(w, "natalia-modas")
			go func() { <-ready; onWindow(func() { bringToFront(window) }) }()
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
		files.ServeHTTP(w, r)
	}))
}

func alreadyRunning() bool {
	c := http.Client{Timeout: 3 * time.Second}
	r, err := c.Get("http://127.0.0.1:" + port + "/__natalia")
	if err != nil {
		return false
	}
	defer r.Body.Close()
	b, _ := io.ReadAll(io.LimitReader(r.Body, 64))
	return string(b) == "natalia-modas"
}

// onWindow runs f on the UI thread and waits; native dialogs must be opened there.
func onWindow(f func()) {
	done := make(chan struct{})
	window.Dispatch(func() { defer close(done); f() })
	<-done
}

func eval(code string) { window.Dispatch(func() { window.Eval(code) }) }

// ---------- folders (names kept from earlier versions so existing data is found) ----------

func dataDir(sub ...string) string {
	base, err := os.UserConfigDir()
	if err != nil {
		base = os.TempDir()
	}
	d := filepath.Join(append([]string{base, "natalia-modas"}, sub...)...)
	os.MkdirAll(d, 0o700)
	return d
}

func documents(sub ...string) string {
	d := filepath.Join(append([]string{documentsDir(), "Natalia Modas"}, sub...)...)
	os.MkdirAll(d, 0o755)
	return d
}

// ---------- the "Android" bridge (same interface as the phone app) ----------

const bridgeJS = `(function(){
if (window.Android) return;
const s = (x) => x == null ? "" : String(x);
window.Android = {
  desktop: true,
  saveFile: (name, text) => { __nm_saveFile(s(name), s(text)); },
  openUrl: (url) => { __nm_openUrl(s(url)); },
  autoBackup: (name, text) => { __nm_autoBackup(s(name), s(text)); },
  print: () => window.print(),
  setTheme: (dark) => { __nm_setTheme(!!dark); },
  fiscal: (id, op, json) => { __nm_fiscal(Number(id), s(op), s(json)); },
};
const Z = "natalia-zoom";
const zoom = (z) => { z = Math.min(2, Math.max(0.6, Math.round(z * 10) / 10)); document.documentElement.style.zoom = z === 1 ? "" : z; try { localStorage.setItem(Z, z); } catch (e) {} };
addEventListener("DOMContentLoaded", () => { try { const z = +localStorage.getItem(Z); if (z && z !== 1) zoom(z); } catch (e) {} });
addEventListener("keydown", (e) => {
  const k = e.key.toLowerCase(), current = () => +(document.documentElement.style.zoom || 1);
  if (k === "f11") { e.preventDefault(); document.fullscreenElement ? document.exitFullscreen() : document.documentElement.requestFullscreen().catch(() => {}); }
  else if (e.ctrlKey && (k === "=" || k === "+")) { e.preventDefault(); zoom(current() + 0.1); }
  else if (e.ctrlKey && k === "-") { e.preventDefault(); zoom(current() - 0.1); }
  else if (e.ctrlKey && k === "0") { e.preventDefault(); zoom(1); }
  else if ((e.ctrlKey && k === "r") || k === "f5") { e.preventDefault(); location.reload(); }
}, true);
})();`

var (
	reBackup   = regexp.MustCompile(`^natalia-backup-[0-9-]+\.json$`)
	reXML      = regexp.MustCompile(`^[0-9]{4}-[0-9]{2}/[A-Za-z0-9-]+\.xml$`)
	reFileName = regexp.MustCompile(`^[A-Za-z0-9._-]+$`)
	reLink     = regexp.MustCompile(`^(https?|mailto|tel):`)
)

const keepBackups = 60

func bindBridge(w webview.WebView) {
	w.Init(bridgeJS)
	w.Bind("__nm_saveFile", func(name, text string) {
		go func() {
			n := filepath.Base(strings.ReplaceAll(name, "\\", "/"))
			if n == "." || n == "/" || n == "" {
				n = "arquivo"
			}
			if f := chooseSavePath(n); f != "" {
				if err := os.WriteFile(f, []byte(text), 0o644); err != nil {
					toast("Não foi possível salvar: " + err.Error())
				}
			}
		}()
	})
	w.Bind("__nm_openUrl", func(u string) {
		if reLink.MatchString(u) {
			openExternal(u)
		}
	})
	w.Bind("__nm_autoBackup", func(name, text string) { go autoBackup(name, text) })
	w.Bind("__nm_setTheme", func(dark bool) { setDarkTheme(w, dark) })
	w.Bind("__nm_fiscal", func(id float64, op, data string) { fiscalQueue <- request{id, op, data} })
	go fiscalWorker()
}

func toast(msg string) {
	b, _ := json.Marshal(msg)
	eval("try{toast(" + string(b) + ")}catch(e){alert(" + string(b) + ")}")
}

func autoBackup(name, text string) {
	n := filepath.Base(name)
	if !reBackup.MatchString(n) {
		return
	}
	dir := documents("backups")
	// Best effort: a failed daily backup must not interrupt the app.
	if os.WriteFile(filepath.Join(dir, n), []byte(text), 0o644) != nil {
		return
	}
	var all []string
	entries, _ := os.ReadDir(dir)
	for _, e := range entries {
		if strings.HasPrefix(e.Name(), "natalia-backup-") && strings.HasSuffix(e.Name(), ".json") {
			all = append(all, e.Name())
		}
	}
	sort.Strings(all)
	for len(all) > keepBackups {
		os.Remove(filepath.Join(dir, all[0]))
		all = all[1:]
	}
}

// ---------- fiscal operations (same contract as MainActivity.kt) ----------

type request struct {
	id       float64
	op, data string
}

var (
	// Single worker: operations share the cached certificate and must not interleave.
	fiscalQueue = make(chan request, 64)
	cachedCert  *fiscal.Cert
)

func b64(s string) ([]byte, error) { return base64.StdEncoding.DecodeString(s) }

func fiscalWorker() {
	for r := range fiscalQueue {
		res, err := fiscalOp(r.op, r.data)
		ok, out := true, any(res)
		if err != nil {
			ok = false
			var off *fiscal.Offline
			var fe *fiscal.Error
			switch {
			case errors.As(err, &off):
				out = map[string]any{"message": off.Msg, "offline": true, "maybe": off.Maybe}
			case errors.As(err, &fe):
				out = map[string]any{"message": fe.Msg}
			default:
				out = map[string]any{"message": "Erro: " + err.Error()}
			}
		}
		b, _ := json.Marshal(out)
		eval(fmt.Sprintf("window.__fx&&__fx(%v,%v,%s)", int64(r.id), ok, b))
	}
}

// File names kept from earlier versions so installed certificates keep working.
func pfxPath() string      { return filepath.Join(dataDir("fiscal"), "cert.pfx") }
func passwordPath() string { return filepath.Join(dataDir("fiscal"), "senha.bin") }

func certificate() (*fiscal.Cert, error) {
	if cachedCert != nil {
		return cachedCert, nil
	}
	pfx, e1 := os.ReadFile(pfxPath())
	sealed, e2 := os.ReadFile(passwordPath())
	if e1 != nil || e2 != nil {
		return nil, &fiscal.Error{Msg: "Cadastre o certificado digital A1 em Ajustes › Nota fiscal."}
	}
	pw, err := unseal(sealed)
	if err != nil {
		return nil, &fiscal.Error{Msg: "A senha do certificado guardada não pôde ser lida neste computador. Cadastre o certificado de novo em Ajustes › Nota fiscal."}
	}
	c, err := fiscal.OpenCert(pfx, pw)
	if err != nil {
		return nil, err
	}
	cachedCert = c
	return c, nil
}

func certInfo(c *fiscal.Cert) map[string]any {
	return map[string]any{"holder": c.Holder, "cnpj": c.CNPJ, "validUntil": c.ValidUntil}
}

func fiscalOp(op, data string) (any, error) {
	var d map[string]any
	if err := json.Unmarshal([]byte(data), &d); err != nil && data != "" {
		return nil, &fiscal.Error{Msg: "Pedido inválido."}
	}
	str := func(k string) string {
		switch v := d[k].(type) {
		case string:
			return v
		case float64:
			return fmt.Sprint(v)
		}
		return ""
	}
	switch op {
	case "certSave":
		b, err := b64(str("pfx"))
		if err != nil {
			return nil, &fiscal.Error{Msg: "Este arquivo não é um certificado digital A1 válido."}
		}
		c, err := fiscal.OpenCert(b, str("certPassword"))
		if err != nil {
			return nil, err
		}
		sealed, err := seal(str("certPassword"))
		if err != nil {
			return nil, &fiscal.Error{Msg: "Não foi possível guardar a senha do certificado: " + err.Error()}
		}
		if err := os.WriteFile(pfxPath(), b, 0o600); err != nil {
			return nil, err
		}
		if err := os.WriteFile(passwordPath(), sealed, 0o600); err != nil {
			return nil, err
		}
		cachedCert = c
		return certInfo(c), nil
	case "certInfo":
		if _, err := os.Stat(pfxPath()); err != nil {
			return nil, nil
		}
		c, err := certificate()
		if err != nil {
			return nil, nil
		}
		return certInfo(c), nil
	case "certDelete":
		os.Remove(pfxPath())
		os.Remove(passwordPath())
		cachedCert = nil
		return map[string]any{}, nil
	case "sign":
		c, err := certificate()
		if err != nil {
			return nil, err
		}
		x, digest, err := fiscal.Sign(str("xml"), str("tag"), c)
		if err != nil {
			return nil, err
		}
		return map[string]any{"xml": x, "digest": digest}, nil
	case "signText":
		c, err := certificate()
		if err != nil {
			return nil, err
		}
		s, err := fiscal.SignText(str("text"), c)
		if err != nil {
			return nil, err
		}
		return map[string]any{"signature": s}, nil
	case "soap":
		c, err := certificate()
		if err != nil {
			return nil, err
		}
		wait := 30 * time.Second
		if t, ok := d["wait"].(float64); ok && t > 0 {
			wait = time.Duration(t) * time.Millisecond
		}
		x, err := fiscal.Send(c, fiscal.Roots(), str("url"), str("service"), str("method"), str("body"), wait)
		if err != nil {
			return nil, err
		}
		return map[string]any{"xml": x}, nil
	case "saveXml":
		name := str("name")
		if !reXML.MatchString(name) {
			return nil, &fiscal.Error{Msg: "Nome de arquivo inválido."}
		}
		p := strings.SplitN(name, "/", 2)
		if err := os.WriteFile(filepath.Join(documents("notas", p[0]), p[1]), []byte(str("xml")), 0o644); err != nil {
			return nil, err
		}
		return map[string]any{}, nil
	case "share":
		// Desktops have no share sheet; saving lets the user attach the file in e-mail or WhatsApp Web.
		name := str("name")
		if !reFileName.MatchString(name) {
			return nil, &fiscal.Error{Msg: "Nome de arquivo inválido."}
		}
		b, err := b64(str("b64"))
		if err != nil {
			return nil, &fiscal.Error{Msg: "Arquivo inválido."}
		}
		if f := chooseSavePath(name); f != "" {
			if err := os.WriteFile(f, b, 0o644); err != nil {
				return nil, err
			}
			showInFolder(f)
		}
		return map[string]any{}, nil
	}
	return nil, &fiscal.Error{Msg: "Operação desconhecida: " + op}
}

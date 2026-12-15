package server

import (
	"bytes"
	"context"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/jackc/pgx/v5"
)

// Tests run against a real Postgres (TEST_DATABASE_URL); the database is reset for each test.
func newTestServer(t *testing.T) (*Server, *httptest.Server) {
	t.Helper()
	url := os.Getenv("TEST_DATABASE_URL")
	if url == "" {
		t.Skip("TEST_DATABASE_URL not set")
	}
	ctx := context.Background()
	conn, err := pgx.Connect(ctx, url)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := conn.Exec(ctx, "drop schema public cascade; create schema public"); err != nil {
		t.Fatal(err)
	}
	conn.Close(ctx)
	s, err := New(ctx, Config{
		DatabaseURL:    url,
		MasterKey:      bytes.Repeat([]byte{7}, 32),
		SetupCode:      "setup-code-123",
		AllowedOrigins: []string{"https://site.example", "null"},
	})
	if err != nil {
		t.Fatal(err)
	}
	ts := httptest.NewServer(s)
	t.Cleanup(func() { ts.Close(); s.Close() })
	return s, ts
}

type client struct {
	t     *testing.T
	base  string
	token string
}

func (c *client) call(method, path string, body any) (int, map[string]any) {
	c.t.Helper()
	var rd *bytes.Reader
	if body != nil {
		b, _ := json.Marshal(body)
		rd = bytes.NewReader(b)
	} else {
		rd = bytes.NewReader(nil)
	}
	req, _ := http.NewRequest(method, c.base+"/api/"+path, rd)
	req.Header.Set("Content-Type", "application/json")
	if c.token != "" {
		req.Header.Set("Authorization", "Bearer "+c.token)
	}
	res, err := http.DefaultClient.Do(req)
	if err != nil {
		c.t.Fatal(err)
	}
	defer res.Body.Close()
	var out map[string]any
	json.NewDecoder(res.Body).Decode(&out)
	return res.StatusCode, out
}

func (c *client) must(method, path string, body any) map[string]any {
	c.t.Helper()
	st, out := c.call(method, path, body)
	if st != 200 {
		c.t.Fatalf("%s %s: %d %v", method, path, st, out)
	}
	return out
}

func dev(name, key string) map[string]any {
	return map[string]any{"deviceName": name, "platform": "android", "deviceKey": key}
}

func with(m map[string]any, kv ...any) map[string]any {
	out := map[string]any{}
	for k, v := range m {
		out[k] = v
	}
	for i := 0; i < len(kv); i += 2 {
		out[kv[i].(string)] = kv[i+1]
	}
	return out
}

const ownerPassword = "senha-forte-1"

func setupOwner(t *testing.T, base string) *client {
	c := &client{t: t, base: base}
	out := c.must("POST", "setup", with(dev("Celular", "devA1"), "setupCode", "setup-code-123", "email", "Loja@Example.com", "password", ownerPassword))
	c.token = out["token"].(string)
	return c
}

func TestSetupAndLogin(t *testing.T) {
	_, ts := newTestServer(t)
	anon := &client{t: t, base: ts.URL}
	if _, out := anon.call("GET", "status", nil); out["account"] != false {
		t.Fatalf("status before setup: %v", out)
	}
	if st, _ := anon.call("POST", "setup", with(dev("X", "devX1"), "setupCode", "wrong-code-xyz", "email", "a@b.co", "password", ownerPassword)); st != 403 {
		t.Fatalf("wrong setup code: %d", st)
	}
	owner := setupOwner(t, ts.URL)
	if st, _ := anon.call("POST", "setup", with(dev("X", "devX1"), "setupCode", "setup-code-123", "email", "x@b.co", "password", ownerPassword)); st != 409 {
		t.Fatalf("second setup: %d", st)
	}
	if st, _ := anon.call("POST", "login", with(dev("PC", "devB1"), "email", "loja@example.com", "password", "errada123")); st != 401 {
		t.Fatalf("wrong password: %d", st)
	}
	if st, _ := anon.call("POST", "login", with(dev("PC", "devB1"), "email", "outra@example.com", "password", ownerPassword)); st != 401 {
		t.Fatalf("wrong email: %d", st)
	}
	out := anon.must("POST", "login", with(dev("PC", "devB1"), "email", " LOJA@example.com ", "password", ownerPassword))
	pc := &client{t: t, base: ts.URL, token: out["token"].(string)}
	list := pc.must("GET", "devices", nil)["devices"].([]any)
	if len(list) != 2 {
		t.Fatalf("devices: %v", list)
	}
	pc.must("POST", "logout", nil)
	if st, _ := pc.call("GET", "devices", nil); st != 401 {
		t.Fatalf("token after logout: %d", st)
	}
	owner.must("GET", "devices", nil)
	if st, _ := (&client{t: t, base: ts.URL, token: "nm_forged"}).call("GET", "devices", nil); st != 401 {
		t.Fatalf("forged token: %d", st)
	}
}

func TestLoginRateLimit(t *testing.T) {
	_, ts := newTestServer(t)
	setupOwner(t, ts.URL)
	anon := &client{t: t, base: ts.URL}
	for i := 0; i < 10; i++ {
		if st, _ := anon.call("POST", "login", with(dev("PC", "devB1"), "email", "loja@example.com", "password", fmt.Sprint("chute", i, "xx"))); st != 401 {
			t.Fatalf("attempt %d: %d", i, st)
		}
	}
	// Even the right password is refused while the address is locked out.
	if st, _ := anon.call("POST", "login", with(dev("PC", "devB1"), "email", "loja@example.com", "password", ownerPassword)); st != 429 {
		t.Fatalf("after 10 failures: %d", st)
	}
}

func TestPairing(t *testing.T) {
	s, ts := newTestServer(t)
	owner := setupOwner(t, ts.URL)
	code := owner.must("POST", "pairing-codes", nil)["code"].(string)
	anon := &client{t: t, base: ts.URL}
	typed := strings.ToLower(strings.ReplaceAll(code, "-", " "))
	out := anon.must("POST", "pair", with(dev("Site", "devW1"), "code", typed))
	if out["token"] == nil {
		t.Fatal("no token")
	}
	if st, _ := anon.call("POST", "pair", with(dev("Site 2", "devW2"), "code", code)); st != 401 {
		t.Fatalf("reused code: %d", st)
	}
	code2 := owner.must("POST", "pairing-codes", nil)["code"].(string)
	s.db.Exec(context.Background(), "update pairing_codes set expires_at = now() - interval '1 second'")
	if st, _ := anon.call("POST", "pair", with(dev("Site 2", "devW2"), "code", code2)); st != 401 {
		t.Fatalf("expired code: %d", st)
	}
	// A code made by a device that was later revoked is dead too.
	code3 := owner.must("POST", "pairing-codes", nil)["code"].(string)
	owner.must("POST", "logout", nil)
	if st, _ := anon.call("POST", "pair", with(dev("Site 3", "devW3"), "code", code3)); st != 401 {
		t.Fatalf("code from revoked device: %d", st)
	}
}

func TestRevokeNeedsPassword(t *testing.T) {
	_, ts := newTestServer(t)
	owner := setupOwner(t, ts.URL)
	anon := &client{t: t, base: ts.URL}
	other := &client{t: t, base: ts.URL, token: anon.must("POST", "login", with(dev("PC", "devB1"), "email", "loja@example.com", "password", ownerPassword))["token"].(string)}
	var otherID float64
	for _, d := range owner.must("GET", "devices", nil)["devices"].([]any) {
		if m := d.(map[string]any); m["current"] == false {
			otherID = m["id"].(float64)
		}
	}
	if st, _ := owner.call("POST", "devices/revoke", map[string]any{"id": otherID, "password": "errada123"}); st != 403 {
		t.Fatalf("revoke with wrong password: %d", st)
	}
	owner.must("POST", "devices/revoke", map[string]any{"id": otherID, "password": ownerPassword})
	if st, _ := other.call("GET", "devices", nil); st != 401 {
		t.Fatalf("revoked device still works: %d", st)
	}
	owner.must("POST", "password", map[string]any{"current": ownerPassword, "new": "nova-senha-2", "signOutOthers": true})
	if st, _ := anon.call("POST", "login", with(dev("PC", "devB1"), "email", "loja@example.com", "password", ownerPassword)); st != 401 {
		t.Fatalf("old password still works: %d", st)
	}
	anon.must("POST", "login", with(dev("PC", "devB1"), "email", "loja@example.com", "password", "nova-senha-2"))
	acts := owner.must("GET", "activity", nil)["activity"].([]any)
	if len(acts) < 4 {
		t.Fatalf("activity: %v", acts)
	}
}

func rec(kind, id string, data any, m int64) map[string]any {
	return map[string]any{"kind": kind, "id": id, "data": data, "m": m}
}

func pullAll(c *client, since float64) ([]map[string]any, float64) {
	var all []map[string]any
	for {
		out := c.must("POST", "sync", map[string]any{"since": since})
		for _, r := range out["records"].([]any) {
			all = append(all, r.(map[string]any))
		}
		since = out["cursor"].(float64)
		if out["more"] != true {
			return all, since
		}
	}
}

func byKey(rs []map[string]any) map[string]map[string]any {
	out := map[string]map[string]any{}
	for _, r := range rs {
		out[r["kind"].(string)+"/"+r["id"].(string)] = r
	}
	return out
}

func TestSyncLastWriteWins(t *testing.T) {
	_, ts := newTestServer(t)
	a := setupOwner(t, ts.URL)
	now := time.Now().UnixMilli()
	a.must("POST", "sync", map[string]any{"push": []any{
		rec("clientes", "1", map[string]any{"nome": "Ana"}, now),
		rec("vendas", "9", map[string]any{"total": 10}, now),
	}})
	a.must("POST", "sync", map[string]any{"push": []any{
		rec("clientes", "1", map[string]any{"nome": "Velha"}, now-5000),
		map[string]any{"kind": "vendas", "id": "9", "m": now + 1, "deleted": true},
	}})
	rs, cursor := pullAll(a, 0)
	k := byKey(rs)
	if k["clientes/1"]["data"].(map[string]any)["nome"] != "Ana" {
		t.Fatalf("older write won: %v", k["clientes/1"])
	}
	if k["vendas/9"]["deleted"] != true || k["vendas/9"]["data"] != nil {
		t.Fatalf("tombstone: %v", k["vendas/9"])
	}
	if k["clientes/1"]["device"] != "devA1" {
		t.Fatalf("device key: %v", k["clientes/1"])
	}
	if rs2, _ := pullAll(a, cursor); len(rs2) != 0 {
		t.Fatalf("cursor didn't advance: %v", rs2)
	}
	// Timestamps from the future are capped so a wrong clock can't win forever.
	a.must("POST", "sync", map[string]any{"push": []any{rec("clientes", "2", map[string]any{"nome": "B"}, now+365*24*3600*1000)}})
	rs, _ = pullAll(a, cursor)
	if m := int64(rs[0]["m"].(float64)); m > time.Now().Add(11*time.Minute).UnixMilli() {
		t.Fatalf("future timestamp kept: %d", m)
	}
}

func TestSyncValidation(t *testing.T) {
	_, ts := newTestServer(t)
	a := setupOwner(t, ts.URL)
	now := time.Now().UnixMilli()
	for name, r := range map[string]map[string]any{
		"unknown kind":        rec("usuarios", "1", map[string]any{}, now),
		"bad id":              rec("clientes", "../x", map[string]any{}, now),
		"other device's disp": rec("disp", "devZZ", map[string]any{}, now),
		"bad cfg":             rec("cfg", "senha", map[string]any{}, now),
		"null data":           rec("clientes", "1", nil, now),
	} {
		if st, _ := a.call("POST", "sync", map[string]any{"push": []any{r}}); st != 400 && st != 403 {
			t.Errorf("%s accepted: %d", name, st)
		}
	}
	if st, _ := a.call("POST", "sync", map[string]any{"push": []any{}, "extra": 1}); st != 400 {
		t.Errorf("unknown field accepted: %d", st)
	}
	a.must("POST", "sync", map[string]any{"push": []any{rec("disp", "devA1", map[string]any{"nome": "Celular"}, now)}})
}

func TestSyncPaging(t *testing.T) {
	_, ts := newTestServer(t)
	a := setupOwner(t, ts.URL)
	now := time.Now().UnixMilli()
	big := strings.Repeat("x", 900_000)
	for i := 0; i < 5; i++ {
		a.must("POST", "sync", map[string]any{"push": []any{rec("foto", fmt.Sprint(i), big, now)}})
	}
	out := a.must("POST", "sync", map[string]any{"since": 0})
	if out["more"] != true || len(out["records"].([]any)) >= 5 {
		t.Fatalf("first page should be partial: more=%v n=%d", out["more"], len(out["records"].([]any)))
	}
	rs, _ := pullAll(a, 0)
	if len(rs) != 5 {
		t.Fatalf("paged pull returned %d", len(rs))
	}
}

func product(eb float64, ed map[string][2]float64, name string) map[string]any {
	total := eb
	for _, v := range ed {
		total += v[0]
	}
	return map[string]any{"id": 1, "nome": name, "eb": eb, "ed": ed, "estoque": total}
}

func TestStockFromTwoDevices(t *testing.T) {
	_, ts := newTestServer(t)
	a := setupOwner(t, ts.URL)
	b := &client{t: t, base: ts.URL, token: (&client{t: t, base: ts.URL}).must("POST", "login", with(dev("PC", "devB1"), "email", "loja@example.com", "password", ownerPassword))["token"].(string)}
	now := time.Now().UnixMilli()
	a.must("POST", "sync", map[string]any{"push": []any{rec("produtos", "1", product(10, nil, "Blusa"), now)}})
	// Both sell at the same time from the same starting point: A sells 2, B sells 3.
	a.must("POST", "sync", map[string]any{"push": []any{rec("produtos", "1", product(10, map[string][2]float64{"devA1": {-2, 1}}, "Blusa"), now+10)}})
	b.must("POST", "sync", map[string]any{"push": []any{rec("produtos", "1", product(10, map[string][2]float64{"devB1": {-3, 1}}, "Blusa"), now+5)}})
	rs, _ := pullAll(a, 0)
	p := byKey(rs)["produtos/1"]["data"].(map[string]any)
	if p["estoque"] != 5.0 {
		t.Fatalf("stock = %v, want 5 (%v)", p["estoque"], p)
	}
	// A newer edit that only renames keeps both devices' movements.
	b.must("POST", "sync", map[string]any{"push": []any{rec("produtos", "1", product(10, map[string][2]float64{"devB1": {-3, 1}}, "Blusa azul"), now+20)}})
	rs, _ = pullAll(a, 0)
	p = byKey(rs)["produtos/1"]["data"].(map[string]any)
	if p["estoque"] != 5.0 || p["nome"] != "Blusa azul" {
		t.Fatalf("after rename: %v", p)
	}
}

func TestConcurrentStockPushes(t *testing.T) {
	_, ts := newTestServer(t)
	owner := setupOwner(t, ts.URL)
	now := time.Now().UnixMilli()
	owner.must("POST", "sync", map[string]any{"push": []any{rec("produtos", "1", product(100, nil, "Calça"), now)}})
	var clients []*client
	for i := 0; i < 8; i++ {
		tok := (&client{t: t, base: ts.URL}).must("POST", "login", with(dev("D", fmt.Sprintf("dev%02d", i)), "email", "loja@example.com", "password", ownerPassword))["token"].(string)
		clients = append(clients, &client{t: t, base: ts.URL, token: tok})
	}
	var wg sync.WaitGroup
	for i, c := range clients {
		wg.Add(1)
		go func() {
			defer wg.Done()
			for v := 1; v <= 5; v++ {
				ed := map[string][2]float64{fmt.Sprintf("dev%02d", i): {float64(-v), float64(v)}}
				c.must("POST", "sync", map[string]any{"push": []any{rec("produtos", "1", product(100, ed, "Calça"), now+int64(v))}})
			}
		}()
	}
	wg.Wait()
	rs, _ := pullAll(owner, 0)
	p := byKey(rs)["produtos/1"]["data"].(map[string]any)
	if p["estoque"] != 60.0 {
		t.Fatalf("stock = %v, want 60 (8 devices x 5 sold)", p["estoque"])
	}
}

func TestWipe(t *testing.T) {
	_, ts := newTestServer(t)
	a := setupOwner(t, ts.URL)
	now := time.Now().UnixMilli()
	a.must("POST", "sync", map[string]any{"push": []any{
		rec("clientes", "1", map[string]any{"nome": "Ana"}, now),
		rec("disp", "devA1", map[string]any{"nome": "Celular"}, now),
	}})
	if out := a.must("GET", "cloud-state", nil); out["empty"] != false {
		t.Fatalf("cloud-state: %v", out)
	}
	if st, _ := a.call("POST", "wipe", map[string]any{"password": "errada123", "at": now + 1}); st != 403 {
		t.Fatalf("wipe without password: %d", st)
	}
	_, cursor := pullAll(a, 0)
	a.must("POST", "wipe", map[string]any{"password": ownerPassword, "at": now + 1})
	rs, _ := pullAll(a, cursor)
	k := byKey(rs)
	if len(rs) != 1 || k["clientes/1"]["deleted"] != true {
		t.Fatalf("wipe should tombstone records but not devices: %v", rs)
	}
	if out := a.must("GET", "cloud-state", nil); out["empty"] != true {
		t.Fatalf("cloud-state after wipe: %v", out)
	}
	a.must("POST", "sync", map[string]any{"push": []any{rec("clientes", "1", map[string]any{"nome": "Nova"}, now+2)}})
	rs, _ = pullAll(a, 0)
	if byKey(rs)["clientes/1"]["deleted"] != false {
		t.Fatal("upload after wipe lost")
	}
}

func TestCORSAndHeaders(t *testing.T) {
	_, ts := newTestServer(t)
	do := func(method, origin string) *http.Response {
		req, _ := http.NewRequest(method, ts.URL+"/api/status", nil)
		if origin != "" {
			req.Header.Set("Origin", origin)
		}
		res, err := http.DefaultClient.Do(req)
		if err != nil {
			t.Fatal(err)
		}
		res.Body.Close()
		return res
	}
	if res := do("GET", "https://evil.example"); res.StatusCode != 403 {
		t.Fatalf("foreign origin: %d", res.StatusCode)
	}
	res := do("OPTIONS", "https://site.example")
	if res.StatusCode != 204 || res.Header.Get("Access-Control-Allow-Origin") != "https://site.example" {
		t.Fatalf("preflight: %d %v", res.StatusCode, res.Header)
	}
	if res := do("GET", "null"); res.StatusCode != 200 {
		t.Fatalf("app origin: %d", res.StatusCode)
	}
	res = do("GET", "")
	if res.Header.Get("X-Content-Type-Options") != "nosniff" || res.Header.Get("Cache-Control") != "no-store" {
		t.Fatalf("headers: %v", res.Header)
	}
	if res := do("POST", ""); res.StatusCode != 405 {
		t.Fatalf("wrong method: %d", res.StatusCode)
	}
}

func testPFX(t *testing.T) []byte {
	if _, err := exec.LookPath("openssl"); err != nil {
		t.Skip("openssl not installed")
	}
	d := t.TempDir()
	cmds := [][]string{
		{"openssl", "req", "-x509", "-newkey", "rsa:2048", "-nodes", "-keyout", "k.pem", "-out", "c.pem", "-days", "30", "-subj", "/CN=LOJA TESTE LTDA:12345678000195"},
		{"openssl", "pkcs12", "-export", "-inkey", "k.pem", "-in", "c.pem", "-out", "c.pfx", "-passout", "pass:1234"},
	}
	for _, a := range cmds {
		cmd := exec.Command(a[0], a[1:]...)
		cmd.Dir = d
		if out, err := cmd.CombinedOutput(); err != nil {
			t.Fatalf("%v: %s", err, out)
		}
	}
	b, err := os.ReadFile(filepath.Join(d, "c.pfx"))
	if err != nil {
		t.Fatal(err)
	}
	return b
}

func TestServerFiscal(t *testing.T) {
	s, ts := newTestServer(t)
	a := setupOwner(t, ts.URL)
	pfx := base64.StdEncoding.EncodeToString(testPFX(t))
	if out := a.must("POST", "fiscal", map[string]any{"op": "certInfo"}); out["none"] != true {
		t.Fatalf("certInfo before save: %v", out)
	}
	if st, _ := a.call("POST", "fiscal", map[string]any{"op": "certSave", "pfx": pfx, "certPassword": "1234", "accountPassword": "errada123"}); st != 403 {
		t.Fatalf("certSave without account password: %d", st)
	}
	if st, out := a.call("POST", "fiscal", map[string]any{"op": "certSave", "pfx": pfx, "certPassword": "errada", "accountPassword": ownerPassword}); st != 422 {
		t.Fatalf("wrong certificate password: %d %v", st, out)
	}
	info := a.must("POST", "fiscal", map[string]any{"op": "certSave", "pfx": pfx, "certPassword": "1234", "accountPassword": ownerPassword})
	if info["cnpj"] != "12345678000195" {
		t.Fatalf("info: %v", info)
	}
	var stored []byte
	s.db.QueryRow(context.Background(), "select password from fiscal_certificate").Scan(&stored)
	if bytes.Contains(stored, []byte("1234")) {
		t.Fatal("certificate password stored in clear")
	}
	xml := `<NFe xmlns="http://www.portalfiscal.inf.br/nfe"><infNFe Id="NFe123" versao="4.00"><x>1</x></infNFe></NFe>`
	out := a.must("POST", "fiscal", map[string]any{"op": "sign", "xml": xml, "tag": "infNFe"})
	if !strings.Contains(out["xml"].(string), "<SignatureValue>") {
		t.Fatalf("sign: %v", out)
	}
	if out := a.must("POST", "fiscal", map[string]any{"op": "signText", "text": "abc"}); out["signature"] == "" {
		t.Fatal("signText empty")
	}
	for _, u := range []string{"https://evil.example/ws", "http://nfe.sefaz.rs.gov.br/ws", "https://nfe.sefaz.rs.gov.br.evil.example/ws", "https://user@nfe.sefaz.rs.gov.br/ws", "https://nfe.sefaz.rs.gov.br:8443/ws"} {
		if st, _ := a.call("POST", "fiscal", map[string]any{"op": "soap", "url": u, "service": "NFeStatusServico4", "method": "nfeStatusServicoNF", "body": "<x/>"}); st != 422 {
			t.Errorf("soap to %s allowed: %d", u, st)
		}
	}
	if st, _ := a.call("POST", "fiscal", map[string]any{"op": "soap", "url": "https://nfe.sefaz.rs.gov.br/ws", "service": `x"><evil`, "method": "m", "body": "<x/>"}); st != 422 {
		t.Errorf("soap service injection allowed: %d", st)
	}
}

func TestMergeStock(t *testing.T) {
	a := []byte(`{"eb":10,"ed":{"x":[-1,1],"y":[-2,2]},"estoque":7}`)
	b := []byte(`{"eb":10,"ed":{"x":[-3,2],"y":[-1,1]},"estoque":6,"nome":"N"}`)
	var got map[string]any
	json.Unmarshal(mergeStock(a, b), &got)
	if got["estoque"] != 5.0 || got["nome"] != "N" {
		t.Fatalf("merge: %v", got)
	}
	if string(mergeStock([]byte(`{"nome":"sem ed"}`), b)) != string(b) {
		t.Fatal("a without ed should return b unchanged")
	}
	if string(mergeStock(a, []byte(`null`))) != "null" {
		t.Fatal("null b")
	}
}

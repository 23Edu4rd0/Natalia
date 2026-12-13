// App de computador (Linux e Windows) da Natália Modas: o mesmo app do celular, com a mesma ponte "Android"
// (arquivos, backup automático, impressão e nota fiscal com certificado A1 e SEFAZ).
"use strict";
const { app, BrowserWindow, protocol, net, ipcMain, dialog, shell, Menu, safeStorage } = require("electron");
const path = require("path"), fs = require("fs"), crypto = require("crypto");
const { pathToFileURL } = require("url");
const F = require("./fiscal-pc");

protocol.registerSchemesAsPrivileged([{ scheme: "app", privileges: { standard: true, secure: true, supportFetchAPI: true, corsEnabled: true } }]);
const WEB = path.join(__dirname, "web");
// pasta de dados fixa, seja qual for o jeito de abrir o programa. Só letras sem acento:
// com "á" no caminho o Chromium não abre o banco (IndexedDB/localStorage) em sistemas sem locale UTF-8.
app.setPath("userData", path.join(app.getPath("appData"), "natalia-modas"));
if (process.platform === "win32") app.setAppUserModelId("br.natalia.modas");
if (!app.requestSingleInstanceLock()) app.quit();
let win;

const documentos = (...p) => { const d = path.join(app.getPath("documents"), "Natalia Modas", ...p); fs.mkdirSync(d, { recursive: true }); return d; };
const pastaFiscal = () => { const d = path.join(app.getPath("userData"), "fiscal"); fs.mkdirSync(d, { recursive: true, mode: 0o700 }); return d; };
const arqFiscal = (n) => path.join(pastaFiscal(), n);

// ---------- senha do certificado: guardada cifrada ----------
// Usa o chaveiro do sistema (safeStorage). Se o sistema não tiver chaveiro, usa uma chave local só deste usuário.
function chaveLocal() {
  const f = arqFiscal("chave.bin");
  if (!fs.existsSync(f)) fs.writeFileSync(f, crypto.randomBytes(32), { mode: 0o600 });
  return fs.readFileSync(f);
}
function cifrar(t) {
  if (safeStorage.isEncryptionAvailable()) return Buffer.concat([Buffer.from([1]), safeStorage.encryptString(t)]);
  const iv = crypto.randomBytes(12), c = crypto.createCipheriv("aes-256-gcm", chaveLocal(), iv);
  const x = Buffer.concat([c.update(t, "utf8"), c.final()]);
  return Buffer.concat([Buffer.from([2]), iv, c.getAuthTag(), x]);
}
function decifrar(b) {
  if (b[0] === 1) return safeStorage.decryptString(b.subarray(1));
  if (b[0] === 2) {
    const d = crypto.createDecipheriv("aes-256-gcm", chaveLocal(), b.subarray(1, 13));
    d.setAuthTag(b.subarray(13, 29));
    return Buffer.concat([d.update(b.subarray(29)), d.final()]).toString("utf8");
  }
  throw new F.FiscalErro("A senha do certificado guardada está danificada. Cadastre o certificado de novo.");
}

// ---------- certificado e raízes ICP-Brasil ----------
let certCache = null, raizes = null;
function cert() {
  if (certCache) return certCache;
  const pfx = arqFiscal("cert.pfx"), senha = arqFiscal("senha.bin");
  if (!fs.existsSync(pfx) || !fs.existsSync(senha)) throw new F.FiscalErro("Cadastre o certificado digital A1 em Ajustes › Nota fiscal.");
  return (certCache = F.abrirCert(fs.readFileSync(pfx), decifrar(fs.readFileSync(senha))));
}
function raizesICP() {
  if (raizes) return raizes;
  const d = path.join(__dirname, "icp");
  return (raizes = fs.existsSync(d) ? fs.readdirSync(d).filter((f) => f.endsWith(".crt")).map((f) => fs.readFileSync(path.join(d, f), "utf8")) : []);
}
const info = (c) => ({ titular: c.titular, cnpj: c.cnpj, validade: c.validade });

/** As mesmas operações fiscais do app Android (Principal.kt). */
async function fiscal(op, d) {
  switch (op) {
    case "certSalvar": {
      const bytes = Buffer.from(String(d.pfx || ""), "base64");
      const c = F.abrirCert(bytes, String(d.senha || ""));
      fs.writeFileSync(arqFiscal("cert.pfx"), bytes, { mode: 0o600 });
      fs.writeFileSync(arqFiscal("senha.bin"), cifrar(String(d.senha || "")), { mode: 0o600 });
      certCache = c;
      return info(c);
    }
    case "certInfo":
      if (!fs.existsSync(arqFiscal("cert.pfx"))) return null;
      try { return info(cert()); } catch (e) { return null; }
    case "certApagar":
      for (const n of ["cert.pfx", "senha.bin"]) fs.rmSync(arqFiscal(n), { force: true });
      certCache = null;
      return {};
    case "assinar": return F.assinar(String(d.xml), String(d.tag), cert());
    case "assinarTexto": return { sig: F.assinarTexto(String(d.texto), cert()) };
    case "soap": {
      const url = String(d.url || "");
      if (!url.startsWith("https://")) throw new F.FiscalErro("Endereço da SEFAZ inválido.");
      const xml = await F.enviar(cert(), raizesICP(), url, String(d.servico), String(d.metodo), String(d.corpo), Number(d.tempo) || 30000);
      return { xml };
    }
    case "salvarXml": {
      const nome = String(d.nome || "");
      if (!/^[0-9]{4}-[0-9]{2}\/[A-Za-z0-9-]+\.xml$/.test(nome)) throw new F.FiscalErro("Nome de arquivo inválido.");
      const [mes, arq] = nome.split("/");
      fs.writeFileSync(path.join(documentos("notas", mes), arq), String(d.xml));
      return {};
    }
    case "compartilhar": {
      // no computador, "enviar" = salvar o arquivo onde a pessoa escolher (para anexar no e-mail/WhatsApp Web)
      const nome = String(d.nome || "");
      if (!/^[A-Za-z0-9._-]+$/.test(nome)) throw new F.FiscalErro("Nome de arquivo inválido.");
      const r = await dialog.showSaveDialog(win, { defaultPath: path.join(app.getPath("documents"), nome) });
      if (!r.canceled && r.filePath) { fs.writeFileSync(r.filePath, Buffer.from(String(d.b64 || ""), "base64")); shell.showItemInFolder(r.filePath); }
      return {};
    }
    default: throw new F.FiscalErro("Operação desconhecida: " + op);
  }
}

// uma operação fiscal de cada vez, como no Android
let fila = Promise.resolve();
function responder(wc, id, ok, r) {
  if (wc.isDestroyed()) return;
  wc.executeJavaScript(`window.__fx&&__fx(${Number(id)},${ok ? "true" : "false"},${JSON.stringify(r === undefined ? null : r)})`).catch(() => {});
}
ipcMain.on("fiscal", (e, id, op, json) => {
  const wc = e.sender;
  fila = fila.then(async () => {
    try { responder(wc, id, true, await fiscal(String(op), JSON.parse(String(json || "{}")))); }
    catch (x) {
      if (x instanceof F.SemConexao) responder(wc, id, false, { msg: x.message, semConexao: true, talvez: !!x.talvez });
      else if (x instanceof F.FiscalErro) responder(wc, id, false, { msg: x.message });
      else responder(wc, id, false, { msg: "Erro: " + ((x && x.message) || String(x)) });
    }
  });
});

// ---------- arquivos ----------
ipcMain.on("salvar", async (_e, nome, texto) => {
  const n = path.basename(String(nome || "arquivo"));
  const r = await dialog.showSaveDialog(win, { defaultPath: path.join(app.getPath("documents"), n) });
  if (!r.canceled && r.filePath) fs.writeFileSync(r.filePath, String(texto));
});
ipcMain.on("backupAuto", (_e, nome, texto) => {
  try {
    const p = documentos("backups"), n = path.basename(String(nome));
    if (!/^natalia-backup-[0-9-]+\.json$/.test(n)) return;
    fs.writeFileSync(path.join(p, n), String(texto));
    const todos = fs.readdirSync(p).filter((f) => /^natalia-backup-.*\.json$/.test(f)).sort();
    for (const f of todos.slice(0, -60)) fs.unlinkSync(path.join(p, f));
  } catch (e) { /* backup automático é melhor esforço; o app continua funcionando */ }
});
ipcMain.on("ativo", (e, nome) => {
  const f = path.normalize(path.join(WEB, String(nome)));
  try { e.returnValue = f.startsWith(WEB + path.sep) ? fs.readFileSync(f).toString("base64") : null; } catch (x) { e.returnValue = null; }
});
ipcMain.on("abrir", (_e, url) => { if (/^(https?|mailto|tel):/.test(String(url))) shell.openExternal(String(url)); });
ipcMain.on("tema", (_e, escuro) => { if (win) win.setBackgroundColor(escuro ? "#121115" : "#f5f4f7"); });

// ---------- janela ----------
function criar() {
  win = new BrowserWindow({
    width: 1100, height: 820, minWidth: 380, minHeight: 560, show: false,
    backgroundColor: "#f5f4f7", title: "Natália Modas", icon: path.join(__dirname, "icone.png"), autoHideMenuBar: true,
    webPreferences: { preload: path.join(__dirname, "preload.js"), contextIsolation: true, sandbox: true, spellcheck: false },
  });
  Menu.setApplicationMenu(null);
  win.once("ready-to-show", () => win.show());
  win.loadURL("app://natalia/index.html");
  win.webContents.setWindowOpenHandler(({ url }) => { if (/^(https?|mailto):/.test(url)) shell.openExternal(url); return { action: "deny" }; });
  win.webContents.on("will-navigate", (e, url) => { if (!url.startsWith("app://")) { e.preventDefault(); if (/^(https?|mailto):/.test(url)) shell.openExternal(url); } });
  win.webContents.on("before-input-event", (e, i) => {
    if (i.type !== "keyDown") return;
    const wc = win.webContents, k = i.key.toLowerCase();
    if (k === "f11") { win.setFullScreen(!win.isFullScreen()); e.preventDefault(); }
    else if (i.control && (k === "=" || k === "+")) { wc.setZoomLevel(Math.min(wc.getZoomLevel() + 0.5, 4)); e.preventDefault(); }
    else if (i.control && k === "-") { wc.setZoomLevel(Math.max(wc.getZoomLevel() - 0.5, -3)); e.preventDefault(); }
    else if (i.control && k === "0") { wc.setZoomLevel(0); e.preventDefault(); }
    else if (i.control && k === "r") { wc.reload(); e.preventDefault(); }
    else if (i.control && i.shift && k === "i") { wc.toggleDevTools(); e.preventDefault(); }
  });
}

app.on("second-instance", () => { if (win) { if (win.isMinimized()) win.restore(); win.focus(); } });
app.whenReady().then(() => {
  protocol.handle("app", (req) => {
    const rel = decodeURIComponent(new URL(req.url).pathname).replace(/^\/+/, "") || "index.html";
    const f = path.normalize(path.join(WEB, rel));
    if (!f.startsWith(WEB + path.sep)) return new Response("", { status: 403 });
    return net.fetch(pathToFileURL(f).toString());
  });
  criar();
});
app.on("window-all-closed", () => app.quit());

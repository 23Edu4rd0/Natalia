// App de computador da Natália Modas: abre o mesmo app do celular e do site, com acesso a arquivos do PC.
const { app, BrowserWindow, protocol, net, ipcMain, dialog, shell, Menu } = require("electron");
const path = require("path"), fs = require("fs"), os = require("os");
const { pathToFileURL } = require("url");

protocol.registerSchemesAsPrivileged([{ scheme: "app", privileges: { standard: true, secure: true, supportFetchAPI: true, corsEnabled: true } }]);
const WEB = path.join(__dirname, "web");
if (!app.requestSingleInstanceLock()) app.quit();
let win;

function pastaBackups() {
  const p = path.join(app.getPath("documents"), "Natalia Modas", "backups");
  fs.mkdirSync(p, { recursive: true });
  return p;
}

function criar() {
  win = new BrowserWindow({
    width: 1280, height: 840, minWidth: 380, minHeight: 560, show: false,
    backgroundColor: "#fdf7f6", title: "Natália Modas", icon: path.join(__dirname, "icone.png"), autoHideMenuBar: true,
    webPreferences: { preload: path.join(__dirname, "preload.js"), contextIsolation: true, sandbox: true, spellcheck: false },
  });
  Menu.setApplicationMenu(null);
  win.once("ready-to-show", () => { win.maximize(); win.show(); });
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
  ipcMain.handle("salvar", async (_e, nome, texto) => {
    const r = await dialog.showSaveDialog(win, { defaultPath: path.join(app.getPath("documents"), String(nome)) });
    if (r.canceled || !r.filePath) return false;
    fs.writeFileSync(r.filePath, String(texto));
    return true;
  });
  ipcMain.on("backupAuto", (_e, nome, texto) => {
    try {
      const p = pastaBackups(), n = path.basename(String(nome));
      if (!/^natalia-backup-[\d-]+\.json$/.test(n)) return;
      fs.writeFileSync(path.join(p, n), String(texto));
      const todos = fs.readdirSync(p).filter((f) => /^natalia-backup-.*\.json$/.test(f)).sort();
      for (const f of todos.slice(0, -60)) fs.unlinkSync(path.join(p, f));
    } catch (e) { /* backup é melhor esforço; o app continua funcionando */ }
  });
  ipcMain.handle("abrirBackups", () => shell.openPath(pastaBackups()));
  ipcMain.handle("bancoAntigo", () => {
    const dirs = [process.env.GESTAO_DATA_DIR,
      process.platform === "win32" ? path.join(process.env.APPDATA || "", "GestaoComercial") : path.join(os.homedir(), ".local", "share", "gestao-comercial")];
    for (const d of dirs.filter(Boolean)) { const f = path.join(d, "gestao.db"); if (fs.existsSync(f)) return fs.readFileSync(f); }
    return null;
  });
  criar();
});
app.on("window-all-closed", () => app.quit());

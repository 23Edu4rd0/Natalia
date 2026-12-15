"use strict";
// Local-first sync: every change is stored on the device first and queued; the queue drains to
// the API whenever there is a connection, like a chat app's outbox.
window.Sync = function (app) {
  const STORE = "natalia-sync-v2";
  const LIST_KINDS = ["produtos", "clientes", "vendas", "pagamentos", "fornecedores", "entradas", "ajustes", "caixa", "notas", "inutil"];
  const DATED = { vendas: "data", pagamentos: "data", entradas: "data", ajustes: "data", caixa: "data", notas: "criada", inutil: "data" };
  // Each device keeps its own certificate and note series, so these fiscal fields never sync.
  const DEVICE_FISCAL = ["cert", "s65", "n65", "s55", "n55"];
  const INTERVAL = 15000, BATCH_BYTES = 1500000, BATCH_MAX = 300;
  const CFG = window.APP_CONFIG || {};
  // The site calls its own origin; the installed apps (file:// or the desktop's local port) call the deployed API.
  const API = (location.protocol === "file:" || location.port === "47815") && CFG.api ? CFG.api.replace(/\/+$/, "") : "/api";

  const hash = (s) => { let h = 0x811c9dc5; for (let i = 0; i < s.length; i++) { h ^= s.charCodeAt(i); h = Math.imul(h, 16777619); } return (h >>> 0).toString(36) + "." + s.length.toString(36); };
  const newKey = () => Date.now().toString(36) + Math.random().toString(36).slice(2, 8);
  let S = { token: "", deviceId: 0, name: "", key: "", cursor: 0, meta: {}, devices: {}, on: false, last: 0 };
  try { Object.assign(S, JSON.parse(localStorage.getItem(STORE)) || {}); } catch (e) { /* start fresh */ }
  if (!S.key) {
    // Stock counters in product data are keyed by device; reusing the old key keeps them attributed.
    try { S.key = (JSON.parse(localStorage.getItem("natalia-nuvem-v1")) || {}).disp || ""; } catch (e) { /* none */ }
    if (!/^[A-Za-z0-9_-]{4,64}$/.test(S.key)) S.key = newKey();
  }
  let saveTimer = 0;
  const persistNow = () => { clearTimeout(saveTimer); try { localStorage.setItem(STORE, JSON.stringify(S)); } catch (e) { /* full: retried on the next change */ } };
  const persist = () => { clearTimeout(saveTimer); saveTimer = setTimeout(persistNow, 400); };
  addEventListener("pagehide", persistNow);
  persistNow();

  const signedIn = () => !!S.token;
  const active = () => !!(S.on && S.token);
  const platform = () => (window.Android && Android.desktop ? "desktop" : window.Android ? "android" : "web");
  const platformName = () => ({ desktop: "Computador", android: "Celular", web: "Navegador" })[platform()];
  const hasNativeFiscal = () => !!(window.Android && Android.fiscal);
  const canEmit = () => hasNativeFiscal() || signedIn();

  let status = { kind: S.token ? "ok" : "off", msg: "" };
  const pendingCount = () => Object.values(S.meta).filter((m) => m[2] === 0).length;
  function setStatus(kind, msg = "") { status = { kind, msg }; try { app.onStatus && app.onStatus(); } catch (e) { /* screen not ready */ } }

  class SyncError extends Error {}
  async function call(path, { method = "GET", body, auth = true } = {}) {
    const headers = { "Content-Type": "application/json" };
    if (auth) {
      if (!S.token) throw new SyncError("Entre na conta da loja.");
      headers.Authorization = "Bearer " + S.token;
    }
    let r;
    try { r = await fetch(API + "/" + path, { method, headers, body: body === undefined ? undefined : JSON.stringify(body), cache: "no-store" }); }
    catch (e) { throw Object.assign(new SyncError("Sem internet"), { network: true }); }
    let j = null;
    try { j = await r.json(); } catch (e) { /* empty body */ }
    if (!r.ok) {
      if (r.status === 401 && j && j.signedOut) dropSession(j.error);
      const err = new SyncError((j && j.error) || "Erro " + r.status);
      Object.assign(err, { status: r.status, offline: !!(j && j.offline), maybe: !!(j && j.maybe) });
      throw err;
    }
    return j || {};
  }
  function dropSession(msg) {
    S.token = ""; S.on = false; S.meta = {}; S.cursor = 0;
    persistNow();
    setStatus("signedOut", msg || "Este aparelho saiu da conta. Entre de novo.");
  }

  // ---- stock merged per device ----
  // A product keeps eb (starting stock) and ed = {deviceKey: [sum of changes, version]};
  // stock = eb + all sums. Each device only writes its own entry, so concurrent sales add up.
  const edSum = (p) => Object.values(p.ed || {}).reduce((s, v) => s + v[0], 0);
  function prepareStock(p) { if (p.eb === undefined) p.eb = (p.estoque || 0) - edSum(p); }
  function adjustStock(p, d) {
    if (!d) return;
    prepareStock(p);
    p.estoque = (p.estoque || 0) + d;
    const ed = p.ed || (p.ed = {}), e = ed[S.key] || [0, 0];
    ed[S.key] = [e[0] + d, e[1] + 1];
  }
  function mergeEd(a, b) {
    const r = { ...(a || {}) };
    for (const [k, v] of Object.entries(b || {})) if (!r[k] || r[k][1] < v[1]) r[k] = v;
    return r;
  }
  function mergeProduct(local, remote) {
    const r = { ...remote, ed: mergeEd(remote.ed, local.ed) };
    if (r.eb === undefined) r.eb = local.eb !== undefined ? local.eb : 0;
    r.estoque = r.eb + edSum(r);
    return r;
  }
  function pullStock(local, remote) {
    const ed = mergeEd(local.ed, remote.ed);
    if (JSON.stringify(ed) === JSON.stringify(local.ed || {})) return false;
    prepareStock(local);
    local.ed = ed;
    local.estoque = local.eb + edSum(local);
    return true;
  }

  // ---- what this device changed ----
  function sharedFiscal(f) { const x = { ...f }; for (const k of DEVICE_FISCAL) delete x[k]; return x; }
  function localRecords() {
    const D = app.D(), out = new Map();
    for (const t of LIST_KINDS) for (const r of D[t]) out.set(t + "/" + r.id, r);
    out.set("cfg/loja", D.loja);
    out.set("cfg/fiscal", sharedFiscal(D.fiscal));
    out.set("disp/" + S.key, { nome: S.name || platformName(), s65: D.fiscal.s65, s55: D.fiscal.s55, cert: !!D.fiscal.cert, fiscal: !!D.fiscal.ativo, nota: canEmit() });
    return out;
  }
  const nextM = (mt) => Math.max(Date.now(), mt ? mt[1] + 1 : 0);
  function scan() {
    if (!active()) return;
    let prepared = 0;
    for (const p of app.D().produtos) if (p.eb === undefined) { prepareStock(p); prepared++; }
    if (prepared) app.saveData();
    const loc = localRecords();
    let n = 0;
    for (const [k, r] of loc) {
      const h = hash(JSON.stringify(r)), mt = S.meta[k];
      if (!mt || mt[0] !== h) { S.meta[k] = [h, nextM(mt), 0]; n++; }
    }
    for (const k in S.meta) {
      const t = k.slice(0, k.indexOf("/"));
      if (LIST_KINDS.includes(t) && !loc.has(k) && S.meta[k][0] !== "x") { S.meta[k] = ["x", nextM(S.meta[k]), 0]; n++; }
    }
    if (n) { persist(); scheduleSend(); }
  }
  let scanTimer = 0;
  function changed() { if (!active()) return; clearTimeout(scanTimer); scanTimer = setTimeout(scan, 500); }
  /** A photo ("foto", product id) or note XML ("xml", key) was stored or removed on this device. */
  function fileChanged(kind, id, value) {
    if (!active()) return;
    const k = kind + "/" + id;
    S.meta[k] = [value ? hash(value) : "x", nextM(S.meta[k]), 0];
    persist();
    scheduleSend();
  }

  // ---- exchange ----
  let sendTimer = 0;
  function scheduleSend() { clearTimeout(sendTimer); sendTimer = setTimeout(() => cycle(), 1200); }
  async function buildRecord(k, loc) {
    const [h, m] = S.meta[k], i = k.indexOf("/"), kind = k.slice(0, i), id = k.slice(i + 1);
    let data = null;
    if (h !== "x") {
      if (kind === "foto") data = app.photos.get(+id) || null;
      else if (kind === "xml") data = (await app.xml.get(id)) || null;
      else data = loc.has(k) ? loc.get(k) : null;
    }
    return data === null ? { kind, id, m, deleted: true } : { kind, id, m, data };
  }
  async function exchange() {
    for (let round = 0; round < 10000; round++) {
      const pending = Object.keys(S.meta).filter((k) => S.meta[k][2] === 0);
      const loc = pending.length ? localRecords() : null, batch = [];
      let size = 0;
      for (const k of pending) {
        const rec = await buildRecord(k, loc), sz = rec.data === undefined ? 60 : JSON.stringify(rec.data).length + 80;
        if (batch.length && (size + sz > BATCH_BYTES || batch.length >= BATCH_MAX)) break;
        batch.push([k, rec.m, rec]);
        size += sz;
      }
      if (pending.length) setStatus("sending", `Enviando ${pending.length} alteraç${pending.length === 1 ? "ão" : "ões"}…`);
      const r = await call("sync", { method: "POST", body: { since: S.cursor, push: batch.map((x) => x[2]) } });
      for (const [k, m] of batch) { const mt = S.meta[k]; if (mt && mt[1] === m) mt[2] = 1; }
      if (r.records.length) await apply(r.records);
      S.cursor = r.cursor;
      persist();
      if (!r.more && batch.length === pending.length) break;
    }
  }
  let applying = false;
  async function apply(rows) {
    const D = app.D(), files = [];
    let changedD = false;
    const resort = new Set();
    for (const r of rows) {
      const k = r.kind + "/" + r.id, mt = S.meta[k];
      if (r.kind === "disp") {
        if (r.id !== S.key) { if (r.deleted) delete S.devices[r.id]; else S.devices[r.id] = { ...r.data, seen: r.updatedAt }; }
        continue;
      }
      const list = LIST_KINDS.includes(r.kind) ? D[r.kind] : null;
      if (mt && r.m <= mt[1]) {
        // This device's version is newer; for a product, still take the other devices' stock.
        if (r.kind === "produtos" && !r.deleted) { const p = list.find((x) => String(x.id) === r.id); if (p && pullStock(p, r.data)) changedD = true; }
        continue;
      }
      if (r.kind === "foto" || r.kind === "xml") { files.push(r); S.meta[k] = [r.deleted ? "x" : hash(r.data), r.m, 1]; continue; }
      let localHash;
      if (r.kind === "cfg") {
        if (r.deleted) continue;
        if (r.id === "loja") { D.loja = { ...app.empty().loja, ...r.data }; localHash = hash(JSON.stringify(D.loja)); }
        else if (r.id === "fiscal") { const own = {}; for (const c of DEVICE_FISCAL) own[c] = D.fiscal[c]; D.fiscal = { ...app.empty().fiscal, ...r.data, ...own }; localHash = hash(JSON.stringify(sharedFiscal(D.fiscal))); }
        else continue;
      } else if (list) {
        const i = list.findIndex((x) => String(x.id) === r.id);
        if (r.deleted) { if (i >= 0) list.splice(i, 1); localHash = "x"; }
        else {
          let d = r.data;
          if (r.kind === "produtos" && i >= 0) d = mergeProduct(list[i], d);
          if (i >= 0) list[i] = d; else list.push(d);
          // Products keep the hash of the server's version, so stock this device added on top is sent back.
          localHash = hash(JSON.stringify(r.kind === "produtos" ? r.data : d));
        }
        if (DATED[r.kind]) resort.add(r.kind);
      } else continue;
      S.meta[k] = [localHash, r.m, 1];
      changedD = true;
    }
    for (const t of resort) { const c = DATED[t]; D[t].sort((a, b) => String(a[c] || "").localeCompare(String(b[c] || ""))); }
    applying = true;
    try {
      for (const r of files) {
        if (r.kind === "foto") await app.photos.set(+r.id, r.deleted ? null : r.data);
        else if (!r.deleted) await app.xml.set(r.id, r.data);
        else await app.xml.del(r.id);
      }
    } finally { applying = false; }
    if (changedD || files.length) {
      D.nv = Math.max(D.nv || 0, ...D.vendas.map((v) => v.num || 0));
      D.ne = Math.max(D.ne || 0, ...D.entradas.map((e) => e.num || 0));
      app.received(!!files.length);
    }
  }

  let cycleTimer = 0, running = null;
  function cycle() {
    clearTimeout(cycleTimer);
    if (!active()) return Promise.resolve();
    if (running) { scheduleSend(); return running; }
    running = (async () => {
      try {
        scan();
        await exchange();
        S.last = Date.now();
        persist();
        setStatus("ok");
      } catch (e) {
        if (e.network) setStatus("offline", "Sem internet. As alterações vão quando a conexão voltar.");
        else if (!S.token) setStatus("signedOut", e.message);
        else setStatus("error", e.message);
      } finally {
        running = null;
        if (active()) cycleTimer = setTimeout(cycle, document.visibilityState === "hidden" ? 60000 : INTERVAL);
      }
    })();
    return running;
  }
  addEventListener("online", () => cycle());
  document.addEventListener("visibilitychange", () => { if (document.visibilityState === "visible") cycle(); });

  // ---- account ----
  const deviceBody = () => ({ deviceName: S.name || platformName(), platform: platform(), deviceKey: S.key });
  function keepSession(r) { S.token = r.token; S.deviceId = r.device.id; S.on = false; S.meta = {}; S.cursor = 0; S.devices = {}; persistNow(); }
  const accountExists = async () => (await call("status", { auth: false })).account;
  async function setup(code, email, password) { keepSession(await call("setup", { method: "POST", auth: false, body: { setupCode: code, email, password, ...deviceBody() } })); }
  async function login(email, password) { keepSession(await call("login", { method: "POST", auth: false, body: { email, password, ...deviceBody() } })); }
  async function pair(code) { keepSession(await call("pair", { method: "POST", auth: false, body: { code, ...deviceBody() } })); }
  const hasData = (D) => !!(D.produtos.length || D.vendas.length || D.clientes.length);
  /** After signing in: "upload" (cloud empty), "download" (this device empty) or "choose". */
  async function situation() {
    const { empty } = await call("cloud-state");
    if (empty) return "upload";
    return hasData(app.D()) ? "choose" : "download";
  }
  /** mode "upload": this device's data replaces the cloud's (needs the password if the cloud has data);
   *  mode "download": this device becomes a copy of the cloud. */
  async function enable(mode, password) {
    S.meta = {}; S.cursor = 0; S.devices = {};
    if (mode === "upload") {
      const { empty } = await call("cloud-state");
      if (!empty) await call("wipe", { method: "POST", body: { password: password || "", at: Date.now() } });
      // Tombstones from the wipe must be skipped, not applied: start reading after them.
      const end = await call("sync", { method: "POST", body: { since: -1, push: [] } });
      await apply(end.records);
      S.cursor = end.cursor;
      S.on = true;
      for (const id of app.photos.ids()) S.meta["foto/" + id] = ["?", Date.now(), 0];
      for (const k of await app.xml.keys()) S.meta["xml/" + k] = ["?", Date.now(), 0];
    } else {
      await app.replaceWithEmpty(DEVICE_FISCAL);
      S.on = true;
      persistNow();
      // Pull everything before comparing, or this device's empty settings would overwrite the cloud's.
      setStatus("sending", "Trazendo os dados da nuvem…");
      await exchange();
    }
    persistNow();
    await cycle();
    uniqueName();
    adjustSeries();
    if (status.kind === "error" || status.kind === "offline") throw new SyncError(status.msg);
  }
  /** Two devices with the default name ("Celular") become "Celular" and "Celular 2". */
  function uniqueName() {
    if (S.name) return;
    const base = platformName(), names = new Set(Object.values(S.devices).map((d) => d && d.nome));
    if (!names.has(base)) return;
    let i = 2;
    while (names.has(base + " " + i)) i++;
    rename(base + " " + i);
  }
  /** A device can't share another's note series, or their numbers would collide. */
  function adjustSeries() {
    if (!canEmit()) return false;
    const f = app.D().fiscal;
    const used = (m) => Object.values(S.devices).filter((d) => d && d.nota).map((d) => +d["s" + m]).filter((x) => x > 0);
    let moved = false;
    for (const m of [65, 55]) {
      const u = used(m);
      if (u.includes(+f["s" + m]) && +f["n" + m] <= 1) { f["s" + m] = Math.max(...u) + 1; f["n" + m] = 1; moved = true; }
    }
    if (moved) { app.saveData(); scan(); }
    return moved;
  }
  function seriesConflicts() {
    const f = app.D().fiscal, r = [];
    if (!canEmit()) return r;
    for (const [id, d] of Object.entries(S.devices)) for (const m of [65, 55]) if (d && d.nota && d.fiscal && +d["s" + m] === +f["s" + m]) r.push({ name: d.nome || "Outro aparelho", mod: m, series: +f["s" + m], id });
    return r;
  }
  async function signOut() {
    try { if (S.token) await call("logout", { method: "POST", body: {} }); } catch (e) { /* leave even offline */ }
    clearTimeout(cycleTimer);
    dropSession("");
    setStatus("off");
  }
  function rename(n) {
    S.name = String(n || "").trim().slice(0, 40);
    persistNow();
    scan();
    if (S.token && S.deviceId) call("devices/rename", { method: "POST", body: { id: S.deviceId, name: S.name || platformName() } }).catch(() => { /* retried on next rename */ });
  }

  // ---- server-side fiscal (lets the site emit notes with the certificate kept on the server) ----
  async function fiscal(op, data = {}) {
    const body = { op };
    const keys = { sign: ["xml", "tag"], signText: ["text"], soap: ["url", "service", "method", "body", "wait"], certSave: ["pfx", "certPassword", "accountPassword"], certDelete: ["accountPassword"], certInfo: [] }[op];
    if (!keys) throw new SyncError("Operação indisponível no site.");
    for (const k of keys) if (data[k] !== undefined) body[k] = data[k];
    const r = await call("fiscal", { method: "POST", body });
    return op === "certInfo" ? (r.none ? null : r) : r;
  }

  if (active()) setTimeout(cycle, 800);

  return {
    key: () => S.key,
    signedIn, active, changed, fileChanged, adjustStock, prepareStock, cycle, canEmit, hasNativeFiscal,
    accountExists, setup, login, pair, situation, enable, signOut, rename, seriesConflicts, adjustSeries, fiscal,
    applying: () => applying,
    createPairingCode: () => call("pairing-codes", { method: "POST", body: {} }),
    devices: async () => (await call("devices")).devices,
    revoke: (id, password) => call("devices/revoke", { method: "POST", body: { id, password } }),
    changePassword: (current, next, signOutOthers) => call("password", { method: "POST", body: { current, new: next, signOutOthers } }),
    activity: async () => (await call("activity")).activity,
    get status() { return { ...status, pending: pendingCount(), last: S.last, name: S.name || platformName(), deviceId: S.deviceId, others: Object.values(S.devices) }; },
    _internal: { S, hash, mergeProduct, pullStock, mergeEd, localRecords, scan, apply },
  };
};

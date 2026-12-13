// Nuvem da Natália Modas: o que muda num aparelho (celular, computador ou site) aparece nos outros.
// Guarda cada registro (peça, venda, cliente, nota, foto, XML...) numa tabela do Supabase,
// com "última alteração vence" por registro e o estoque somado por aparelho (duas vendas ao mesmo tempo não se perdem).
"use strict";
window.Nuvem = function (ap) {
  const CH = "natalia-nuvem-v1";
  const TIPOS = ["produtos", "clientes", "vendas", "pagamentos", "fornecedores", "entradas", "ajustes", "caixa", "notas", "inutil"];
  const COM_DATA = { vendas: "data", pagamentos: "data", entradas: "data", ajustes: "data", caixa: "data", notas: "criada", inutil: "data" };
  const FIS_LOCAL = ["cert", "s65", "n65", "s55", "n55"]; // cada aparelho tem o seu certificado e a sua série
  const PAG = 200, INTERVALO = 15000;
  const CFG = window.NUVEM_CFG || {};

  const hash = (s) => { let h = 0x811c9dc5; for (let i = 0; i < s.length; i++) { h ^= s.charCodeAt(i); h = Math.imul(h, 16777619); } return (h >>> 0).toString(36) + "." + s.length.toString(36); };
  const novoDisp = () => Date.now().toString(36) + Math.random().toString(36).slice(2, 8);
  let E = { url: "", chave: "", sessao: null, email: "", disp: "", nome: "", cursor: "", meta: {}, disps: {}, ligado: false, ultima: 0 };
  try { Object.assign(E, JSON.parse(localStorage.getItem(CH)) || {}); } catch (e) { /* começa do zero */ }
  if (!E.disp) E.disp = novoDisp();
  let tGuardar = 0;
  const guardarJa = () => { clearTimeout(tGuardar); try { localStorage.setItem(CH, JSON.stringify(E)); } catch (e) { /* sem espaço: tenta de novo na próxima */ } };
  const guardar = () => { clearTimeout(tGuardar); tGuardar = setTimeout(guardarJa, 400); };
  addEventListener("pagehide", guardarJa);
  guardarJa();

  const url = () => (E.url || CFG.url || "").replace(/\/+$/, "");
  const chave = () => E.chave || CFG.chave || "";
  const configurada = () => !!(url() && chave());
  const ligada = () => !!(E.ligado && E.sessao && configurada());
  /** Só o app instalado (celular ou computador) emite nota; o site não. */
  const emite = () => !!(window.Android && Android.fiscal);
  const plataforma = () => (window.Android && Android.pc ? "Computador" : window.Android ? "Celular" : "Navegador");

  // ---------- estado para a tela ----------
  let estado = { tipo: "desligada", msg: "" };
  const pendentes = () => Object.values(E.meta).filter((m) => m[2] === 0).length;
  function mudarEstado(tipo, msg = "") { estado = { tipo, msg }; try { ap.aoEstado && ap.aoEstado(); } catch (e) { /* tela pode não estar pronta */ } }

  // ---------- HTTP ----------
  class ErroNuvem extends Error {}
  async function req(caminho, { metodo = "GET", corpo, auth = true, tentou = false } = {}) {
    const h = { apikey: chave(), "Content-Type": "application/json" };
    if (auth) { await tokenValido(); h.Authorization = "Bearer " + E.sessao.access_token; }
    let r;
    try { r = await fetch(url() + caminho, { method: metodo, headers: h, body: corpo === undefined ? undefined : JSON.stringify(corpo) }); }
    catch (e) { throw Object.assign(new ErroNuvem("Sem internet"), { rede: true }); }
    if (r.status === 401 && auth && !tentou) { await renovar(true); return req(caminho, { metodo, corpo, auth, tentou: true }); }
    const t = await r.text();
    let j = null;
    try { j = t ? JSON.parse(t) : null; } catch (e) { /* resposta sem JSON */ }
    if (!r.ok) {
      const m = (j && (j.error_description || j.msg || j.message || j.error)) || "Erro " + r.status;
      throw Object.assign(new ErroNuvem(traduzir(m)), { status: r.status, codigo: j && (j.error_code || j.code) });
    }
    return j;
  }
  function traduzir(m) {
    const s = String(m);
    if (/invalid login credentials/i.test(s)) return "E-mail ou senha errados.";
    if (/email not confirmed/i.test(s)) return "Falta confirmar o e-mail: abra a mensagem que chegou no seu e-mail, toque no link e depois em Entrar.";
    if (/already registered|already exists/i.test(s)) return "Já existe uma conta com esse e-mail. Toque em Entrar.";
    if (/password should be at least|weak password/i.test(s)) return "A senha precisa ter pelo menos 6 caracteres.";
    if (/unable to validate email|invalid email/i.test(s)) return "Esse e-mail não é válido.";
    if (/rate limit|too many/i.test(s)) return "Muitas tentativas. Espere um minuto e tente de novo.";
    if (/relation .*registros.* does not exist|could not find the (table|function)/i.test(s)) return "O banco da nuvem ainda não foi preparado: rode o arquivo supabase.sql no Supabase (SQL Editor).";
    if (/invalid api key|no api key/i.test(s)) return "A chave do projeto está errada.";
    return s;
  }

  // ---------- login ----------
  function guardarSessao(j) {
    E.sessao = { access_token: j.access_token, refresh_token: j.refresh_token, expira: Date.now() + (j.expires_in || 3600) * 1000, usuario: j.user && j.user.id };
    E.email = (j.user && j.user.email) || E.email;
    guardarJa();
  }
  let renovando = null;
  async function renovar(forcar) {
    if (!E.sessao) throw new ErroNuvem("Entre na sua conta da nuvem de novo.");
    if (!forcar && E.sessao.expira - Date.now() > 120000) return;
    if (!renovando) renovando = (async () => {
      try { guardarSessao(await req("/auth/v1/token?grant_type=refresh_token", { metodo: "POST", corpo: { refresh_token: E.sessao.refresh_token }, auth: false })); }
      catch (e) {
        if (!e.rede) { E.sessao = null; guardarJa(); mudarEstado("entrar", "Entre na sua conta da nuvem de novo."); }
        throw e;
      } finally { renovando = null; }
    })();
    return renovando;
  }
  const tokenValido = () => renovar(false);

  async function entrar(email, senha) {
    guardarSessao(await req("/auth/v1/token?grant_type=password", { metodo: "POST", corpo: { email: email.trim(), password: senha }, auth: false }));
  }
  /** Cria a conta. Devolve false se o Supabase pediu para confirmar o e-mail antes de entrar. */
  async function criarConta(email, senha) {
    const j = await req("/auth/v1/signup", { metodo: "POST", corpo: { email: email.trim(), password: senha }, auth: false });
    if (j && j.access_token) { guardarSessao(j); return true; }
    if (j && j.user && Array.isArray(j.user.identities) && !j.user.identities.length) throw new ErroNuvem("Já existe uma conta com esse e-mail. Toque em Entrar.");
    return false;
  }

  // ---------- estoque somado por aparelho ----------
  // Cada peça guarda: eb (estoque de partida) e ed = {aparelho: [soma das mudanças, versão]}.
  // estoque = eb + soma de todos os aparelhos. Cada aparelho só mexe na sua própria entrada.
  const somaEd = (p) => Object.values(p.ed || {}).reduce((s, v) => s + v[0], 0);
  function prepararEstoque(p) { if (p.eb === undefined) p.eb = (p.estoque || 0) - somaEd(p); }
  function mexerEstoque(p, d) {
    if (!d) return;
    prepararEstoque(p);
    p.estoque = (p.estoque || 0) + d;
    const ed = p.ed || (p.ed = {}), e = ed[E.disp] || [0, 0];
    ed[E.disp] = [e[0] + d, e[1] + 1];
  }
  function juntarEd(a, b) {
    const r = { ...(a || {}) };
    for (const [k, v] of Object.entries(b || {})) if (!r[k] || r[k][1] < v[1]) r[k] = v;
    return r;
  }
  /** Peça que veio da nuvem (mais nova) + o que este aparelho tem de estoque. */
  function mesclarProduto(local, remoto) {
    const r = { ...remoto, ed: juntarEd(remoto.ed, local.ed) };
    if (r.eb === undefined) r.eb = local.eb !== undefined ? local.eb : 0;
    r.estoque = r.eb + somaEd(r);
    return r;
  }
  /** Peça da nuvem mais velha que a local: só traz o estoque dos outros aparelhos. */
  function trazerEstoque(local, remoto) {
    const ed = juntarEd(local.ed, remoto.ed);
    if (JSON.stringify(ed) === JSON.stringify(local.ed || {})) return false;
    prepararEstoque(local);
    local.ed = ed;
    local.estoque = local.eb + somaEd(local);
    return true;
  }

  // ---------- o que este aparelho mudou ----------
  function fiscalComum(f) { const x = { ...f }; for (const k of FIS_LOCAL) delete x[k]; return x; }
  function registrosLocais() {
    const D = ap.D(), out = new Map();
    for (const t of TIPOS) for (const r of D[t]) out.set(t + "/" + r.id, r);
    out.set("cfg/loja", D.loja);
    out.set("cfg/fiscal", fiscalComum(D.fiscal));
    out.set("disp/" + E.disp, { nome: E.nome || plataforma(), s65: D.fiscal.s65, s55: D.fiscal.s55, cert: !!D.fiscal.cert, fiscal: !!D.fiscal.ativo, nota: emite() });
    return out;
  }
  const proxM = (mt) => Math.max(Date.now(), mt ? mt[1] + 1 : 0);
  function varrer() {
    if (!ligada()) return;
    for (const p of ap.D().produtos) prepararEstoque(p);
    const loc = registrosLocais();
    let n = 0;
    for (const [k, r] of loc) {
      const h = hash(JSON.stringify(r)), mt = E.meta[k];
      if (!mt || mt[0] !== h) { E.meta[k] = [h, proxM(mt), 0]; n++; }
    }
    for (const k in E.meta) {
      const t = k.slice(0, k.indexOf("/"));
      if (TIPOS.includes(t) && !loc.has(k) && E.meta[k][0] !== "x") { E.meta[k] = ["x", proxM(E.meta[k]), 0]; n++; }
    }
    if (n) { guardar(); agendarEnvio(); }
  }
  let tVarrer = 0;
  function mudou() { if (!ligada()) return; clearTimeout(tVarrer); tVarrer = setTimeout(varrer, 500); }
  /** Foto (tipo "foto", id da peça) ou XML (tipo "xml", chave) gravado ou apagado neste aparelho. */
  function arquivo(tipo, id, valor) {
    if (!ligada()) return;
    const k = tipo + "/" + id;
    E.meta[k] = [valor ? hash(valor) : "x", proxM(E.meta[k]), 0];
    guardar();
    agendarEnvio();
  }

  // ---------- enviar ----------
  let enviando = null, tEnvio = 0;
  function agendarEnvio() { clearTimeout(tEnvio); tEnvio = setTimeout(() => ciclo(), 1200); }
  async function montar(k, loc) {
    const [h, m] = E.meta[k], i = k.indexOf("/"), tipo = k.slice(0, i), id = k.slice(i + 1);
    let dados = null;
    if (h !== "x") {
      if (tipo === "foto") dados = ap.fotos.get(+id) || null;
      else if (tipo === "xml") dados = (await ap.xml.get(id)) || null;
      else dados = loc.has(k) ? loc.get(k) : null;
    }
    return { tipo, id, dados, m, apagado: dados === null, disp: E.disp };
  }
  async function enviar() {
    if (enviando) return enviando;
    enviando = (async () => {
      for (let volta = 0; volta < 1000; volta++) {
        const pend = Object.keys(E.meta).filter((k) => E.meta[k][2] === 0);
        if (!pend.length) break;
        const loc = registrosLocais(), lote = [];
        let tam = 0;
        for (const k of pend) {
          const reg = await montar(k, loc), sz = reg.dados === null ? 60 : JSON.stringify(reg.dados).length + 80;
          if (lote.length && (tam + sz > 1500000 || lote.length >= 300)) break;
          lote.push([k, reg.m, reg]);
          tam += sz;
        }
        mudarEstado("enviando", `Enviando ${pend.length} alteraç${pend.length === 1 ? "ão" : "ões"}…`);
        await req("/rest/v1/rpc/gravar", { metodo: "POST", corpo: { regs: lote.map((x) => x[2]) } });
        for (const [k, m] of lote) { const mt = E.meta[k]; if (mt && mt[1] === m) mt[2] = 1; }
        guardar();
      }
    })();
    try { await enviando; } finally { enviando = null; }
  }

  // ---------- receber ----------
  async function receber() {
    let filtro = "";
    if (E.cursor) filtro = "&atualizado=gte." + encodeURIComponent(new Date(Date.parse(E.cursor) - 60000).toISOString());
    for (let volta = 0; volta < 10000; volta++) {
      const rows = await req("/rest/v1/registros?select=tipo,id,dados,m,apagado,disp,atualizado&order=atualizado.asc,tipo.asc,id.asc&limit=" + PAG + filtro);
      if (rows.length) {
        await aplicar(rows);
        const ult = rows[rows.length - 1].atualizado;
        if (!E.cursor || Date.parse(ult) >= Date.parse(E.cursor)) E.cursor = ult;
        filtro = "&atualizado=gt." + encodeURIComponent(ult);
        guardar();
      }
      if (rows.length < PAG) break;
    }
  }
  let aplicando = false;
  async function aplicar(rows) {
    const D = ap.D(), loc = registrosLocais();
    const novos = [], arqs = [];
    let mudouD = false, ordenar = new Set();
    for (const r of rows) {
      const k = r.tipo + "/" + r.id, mt = E.meta[k];
      if (r.tipo === "disp") { if (r.id !== E.disp) { if (r.apagado) delete E.disps[r.id]; else E.disps[r.id] = { ...r.dados, visto: r.atualizado }; } continue; }
      const lista = TIPOS.includes(r.tipo) ? D[r.tipo] : null;
      if (mt && r.m <= mt[1]) {
        // a versão deste aparelho é a mais nova; numa peça, ainda assim junta o estoque dos outros aparelhos
        if (r.tipo === "produtos" && !r.apagado) { const p = lista.find((x) => String(x.id) === r.id); if (p && trazerEstoque(p, r.dados)) mudouD = true; }
        continue;
      }
      if (r.tipo === "foto" || r.tipo === "xml") { arqs.push(r); E.meta[k] = [r.apagado ? "x" : hash(r.dados), r.m, 1]; continue; }
      let hLocal;
      if (r.tipo === "cfg") {
        if (r.apagado) continue;
        if (r.id === "loja") { D.loja = { ...ap.vazio().loja, ...r.dados }; hLocal = hash(JSON.stringify(D.loja)); }
        else if (r.id === "fiscal") { const loc2 = {}; for (const c of FIS_LOCAL) loc2[c] = D.fiscal[c]; D.fiscal = { ...ap.vazio().fiscal, ...r.dados, ...loc2 }; hLocal = hash(JSON.stringify(fiscalComum(D.fiscal))); }
        else continue;
      } else if (lista) {
        const i = lista.findIndex((x) => String(x.id) === r.id);
        if (r.apagado) { if (i >= 0) lista.splice(i, 1); hLocal = "x"; }
        else {
          let d = r.dados;
          if (r.tipo === "produtos" && i >= 0) d = mesclarProduto(lista[i], d);
          if (i >= 0) lista[i] = d; else { lista.push(d); novos.push(r.tipo); }
          // peça: guarda o "hash" da versão da nuvem; se o estoque local somou algo, a diferença é enviada depois
          hLocal = hash(JSON.stringify(r.tipo === "produtos" ? r.dados : d));
        }
        if (COM_DATA[r.tipo]) ordenar.add(r.tipo);
      } else continue;
      E.meta[k] = [hLocal, r.m, 1];
      mudouD = true;
    }
    for (const t of ordenar) { const c = COM_DATA[t]; D[t].sort((a, b) => String(a[c] || "").localeCompare(String(b[c] || ""))); }
    aplicando = true;
    try {
      for (const r of arqs) {
        if (r.tipo === "foto") await ap.fotos.set(+r.id, r.apagado ? null : r.dados);
        else if (!r.apagado) await ap.xml.set(r.id, r.dados);
        else await ap.xml.del(r.id);
      }
    } finally { aplicando = false; }
    if (mudouD || arqs.length) {
      D.nv = Math.max(D.nv || 0, ...D.vendas.map((v) => v.num || 0));
      D.ne = Math.max(D.ne || 0, ...D.entradas.map((e) => e.num || 0));
      ap.recebido(!!arqs.length);
    }
  }

  // ---------- ciclo ----------
  let tCiclo = 0, rodando = null;
  function ciclo() {
    clearTimeout(tCiclo);
    if (!ligada()) return Promise.resolve();
    if (rodando) { agendarEnvio(); return rodando; }
    rodando = (async () => {
      try {
        varrer();
        await enviar();
        await receber();
        E.ultima = Date.now();
        guardar();
        mudarEstado("ok");
      } catch (e) {
        if (e.rede) mudarEstado("offline", "Sem internet. As alterações vão quando a conexão voltar.");
        else if (!E.sessao) mudarEstado("entrar", e.message);
        else mudarEstado("erro", e.message);
      } finally {
        rodando = null;
        if (ligada()) tCiclo = setTimeout(ciclo, document.visibilityState === "hidden" ? 60000 : INTERVALO);
      }
    })();
    return rodando;
  }
  addEventListener("online", () => ciclo());
  document.addEventListener("visibilitychange", () => { if (document.visibilityState === "visible") ciclo(); });

  // ---------- ligar / desligar ----------
  const temDados = (D) => !!(D.produtos.length || D.vendas.length || D.clientes.length);
  /** Depois de entrar: vê se a nuvem já tem dados. Devolve "vazia", "igual" ou "escolher". */
  async function situacao() {
    const r = await req("/rest/v1/registros?select=id&tipo=neq.disp&limit=1");
    if (!r.length) return "vazia";
    return temDados(ap.D()) ? "escolher" : "baixar";
  }
  /** modo: "enviar" (os dados deste aparelho vão para a nuvem, substituindo os de lá) ou "baixar" (este aparelho fica igual à nuvem). */
  async function ligar(modo) {
    E.meta = {};
    E.cursor = "";
    E.disps = {};
    if (modo === "enviar") {
      await req("/rest/v1/rpc/limpar", { metodo: "POST", corpo: {} });
      E.ligado = true;
      for (const id of ap.fotos.ids()) E.meta["foto/" + id] = ["?", Date.now(), 0];
      for (const k of await ap.xml.chaves()) E.meta["xml/" + k] = ["?", Date.now(), 0];
    } else {
      await ap.trocarPorVazio(FIS_LOCAL);
      E.ligado = true;
      guardarJa();
      // primeiro recebe tudo; só depois compara e envia (senão a configuração vazia daqui iria por cima da da nuvem)
      mudarEstado("enviando", "Trazendo os dados da nuvem…");
      await receber();
    }
    guardarJa();
    await ciclo();
    nomeUnico();
    ajustarSeries();
    if (estado.tipo === "erro" || estado.tipo === "offline") throw new ErroNuvem(estado.msg);
  }
  /** Dois aparelhos com o mesmo nome padrão ("Celular") viram "Celular" e "Celular 2". */
  function nomeUnico() {
    if (E.nome) return;
    const base = plataforma(), nomes = new Set(Object.values(E.disps).map((d) => d && d.nome));
    if (!nomes.has(base)) return;
    let i = 2;
    while (nomes.has(base + " " + i)) i++;
    E.nome = base + " " + i;
    guardarJa();
    varrer();
  }
  /** Este aparelho não pode usar a mesma série de nota de outro aparelho (os números se repetiriam). */
  function ajustarSeries() {
    if (!emite()) return false;
    const D = ap.D(), f = D.fiscal;
    const usadas = (m) => Object.values(E.disps).filter((d) => d && d.nota).map((d) => +d["s" + m]).filter((x) => x > 0);
    let mudouS = false;
    for (const m of [65, 55]) {
      const u = usadas(m);
      if (u.includes(+f["s" + m]) && +f["n" + m] <= 1) { f["s" + m] = Math.max(...u) + 1; f["n" + m] = 1; mudouS = true; }
    }
    if (mudouS) { ap.salvarDados(); varrer(); }
    return mudouS;
  }
  /** Aparelhos que usam a mesma série que este. */
  function conflitosSerie() {
    const f = ap.D().fiscal, r = [];
    for (const [id, d] of Object.entries(E.disps)) for (const m of [65, 55]) if (d && d.nota && d.fiscal && emite() && +d["s" + m] === +f["s" + m]) r.push({ nome: d.nome || "Outro aparelho", mod: m, serie: +f["s" + m], id });
    return r;
  }
  async function sair() {
    try { if (E.sessao) await req("/auth/v1/logout", { metodo: "POST", corpo: {} }); } catch (e) { /* sai mesmo sem internet */ }
    E.ligado = false; E.sessao = null; E.meta = {}; E.cursor = ""; E.disps = {};
    clearTimeout(tCiclo);
    guardarJa();
    mudarEstado("desligada");
  }
  function configurar(u, c) { E.url = String(u || "").trim(); E.chave = String(c || "").trim(); guardarJa(); }

  if (ligada()) setTimeout(ciclo, 800);
  else if (E.ligado && !E.sessao) mudarEstado("entrar", "Entre na sua conta da nuvem de novo.");

  return {
    disp: () => E.disp,
    ligada, configurada, mudou, arquivo, mexerEstoque, prepararEstoque, ciclo, entrar, criarConta, situacao, ligar, sair, configurar,
    conflitosSerie, ajustarSeries, aplicando: () => aplicando,
    get estado() { return { ...estado, pendentes: pendentes(), ultima: E.ultima, email: E.email, url: url(), chave: chave(), fixa: !!(CFG.url && CFG.chave), nome: E.nome || plataforma(), aparelhos: Object.values(E.disps) }; },
    renomear(n) { E.nome = String(n || "").trim().slice(0, 40); guardarJa(); varrer(); },
    _interno: { E, hash, mesclarProduto, trazerEstoque, juntarEd, registrosLocais, varrer, aplicar },
  };
};

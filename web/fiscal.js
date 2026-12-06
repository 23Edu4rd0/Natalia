// Nota fiscal eletrônica (NF-e modelo 55 e NFC-e modelo 65, layout 4.00).
// Aqui fica só a parte que não depende do estado do app: montar o XML (já em forma canônica,
// para a assinatura bater), QR Code, mensagens para a SEFAZ, leitura das respostas e o DANFE.
// Assinar e transmitir é com o código nativo (Fiscal.kt), que guarda o certificado.
"use strict";
(function (G) {
const NS = "http://www.portalfiscal.inf.br/nfe";
const UFS = { AC: 12, AL: 27, AP: 16, AM: 13, BA: 29, CE: 23, DF: 53, ES: 32, GO: 52, MA: 21, MT: 51, MS: 50, MG: 31, PA: 15, PB: 25, PR: 41, PE: 26, PI: 22, RJ: 33, RN: 24, RS: 43, RO: 11, RR: 14, SC: 42, SP: 35, SE: 28, TO: 17 };
const HOMOLOG_ITEM = "NOTA FISCAL EMITIDA EM AMBIENTE DE HOMOLOGACAO - SEM VALOR FISCAL";
const HOMOLOG_DEST = "NF-E EMITIDA EM AMBIENTE DE HOMOLOGACAO - SEM VALOR FISCAL";
const TRIB_SN = [["102", "102 · Tributada pelo Simples, sem crédito (mais comum)"], ["103", "103 · Isenção do ICMS no Simples por faixa de receita"], ["300", "300 · Imune"], ["400", "400 · Não tributada pelo Simples"], ["500", "500 · ICMS já cobrado por substituição tributária"]];
const TRIB_RN = [["00", "00 · Tributada integralmente"], ["40", "40 · Isenta"], ["41", "41 · Não tributada"], ["60", "60 · ICMS cobrado antes por substituição tributária"]];
const ORIGENS = [["0", "0 · Nacional"], ["1", "1 · Importada direto"], ["2", "2 · Importada, comprada no Brasil"], ["3", "3 · Nacional com mais de 40% importado"], ["5", "5 · Nacional com até 40% importado"], ["8", "8 · Nacional com mais de 70% importado"]];

// ---------- utilidades ----------
const dig = s => String(s ?? "").replace(/\D/g, "");
const alnum = s => String(s ?? "").replace(/[^0-9A-Za-z]/g, "").toUpperCase();
/** Texto para o XML: sem caracteres de controle, espaços simples, no máximo n letras, escapado como na forma canônica. */
function tx(s, n) {
  let t = String(s ?? "").replace(/[\u0000-\u001f\u007f]/g, " ").replace(/\s+/g, " ").trim();
  if (n && t.length > n) t = t.slice(0, n).trim();
  return t.replace(/&/g, "&amp;").replace(/</g, "&lt;").replace(/>/g, "&gt;");
}
const tag = (n, v) => `<${n}>${v}</${n}>`;
const opt = (n, v) => (v === undefined || v === null || v === "" ? "" : tag(n, v));
const d2 = c => (Math.round(c) / 100).toFixed(2);             // centavos → "12.34"
const q4 = q => Number(q).toFixed(4);
const pct = p => Number(p || 0).toFixed(2);
function ratear(total, pesos) {
  const r = pesos.map(() => 0), soma = pesos.reduce((a, b) => a + b, 0);
  if (total <= 0 || soma <= 0) return r;
  let usado = 0;
  for (let i = 0; i < pesos.length; i++) { r[i] = i === pesos.length - 1 ? total - usado : Math.floor(total * pesos[i] / soma); usado += r[i] }
  return r;
}
/** Data/hora no formato da NF-e com o fuso do aparelho: 2026-12-05T14:30:00-03:00 */
function dataHora(d) {
  d = d ? new Date(d) : new Date();
  const z = -d.getTimezoneOffset(), p = n => String(Math.abs(n)).padStart(2, "0");
  const l = new Date(d.getTime() + z * 6e4).toISOString().slice(0, 19);
  return `${l}${z >= 0 ? "+" : "-"}${p(Math.trunc(z / 60))}:${p(z % 60)}`;
}
function dvChave(c43) { let s = 0, p = 2; for (let i = c43.length - 1; i >= 0; i--) { s += +c43[i] * p; p = p === 9 ? 2 : p + 1 } const r = s % 11; return r < 2 ? 0 : 11 - r }
function cpfOk(c) { c = dig(c); if (c.length !== 11 || /^(\d)\1+$/.test(c)) return false; for (const n of [9, 10]) { let s = 0; for (let i = 0; i < n; i++) s += +c[i] * (n + 1 - i); if ((s * 10 % 11) % 10 !== +c[n]) return false } return true }
function cnpjOk(c) {
  c = alnum(c); if (c.length !== 14 || /^(\w)\1+$/.test(c) || !/^\d{2}$/.test(c.slice(12))) return false;
  const v = ch => ch.charCodeAt(0) - 48, calc = n => { let s = 0, p = 2; for (let i = n - 1; i >= 0; i--) { s += v(c[i]) * p; p = p === 9 ? 2 : p + 1 } const r = s % 11; return r < 2 ? 0 : 11 - r };
  return calc(12) === +c[12] && calc(13) === +c[13];
}
const gtinOk = g => { g = String(g || ""); if (!/^(\d{8}|\d{12}|\d{13}|\d{14})$/.test(g)) return false; let s = 0; const n = g.length; for (let i = 0; i < n - 1; i++) s += +g[i] * ((n - 1 - i) % 2 ? 3 : 1); return (10 - s % 10) % 10 === +g[n - 1] };

// SHA-1 (para o QR Code da NFC-e). Retorna hexadecimal maiúsculo.
function sha1(msg) {
  const b = new TextEncoder().encode(msg), l = b.length, n = ((l + 8 >> 6) + 1) * 16, w = new Array(n).fill(0);
  for (let i = 0; i < l; i++) w[i >> 2] |= b[i] << (24 - (i % 4) * 8);
  w[l >> 2] |= 0x80 << (24 - (l % 4) * 8); w[n - 1] = l * 8;
  let h0 = 0x67452301, h1 = 0xefcdab89, h2 = 0x98badcfe, h3 = 0x10325476, h4 = 0xc3d2e1f0; const W = new Array(80);
  const rl = (x, c) => (x << c) | (x >>> (32 - c));
  for (let i = 0; i < n; i += 16) {
    let a = h0, bb = h1, c = h2, d = h3, e = h4;
    for (let t = 0; t < 80; t++) {
      W[t] = t < 16 ? w[i + t] | 0 : rl(W[t - 3] ^ W[t - 8] ^ W[t - 14] ^ W[t - 16], 1);
      const f = t < 20 ? (bb & c) | (~bb & d) : t < 40 ? bb ^ c ^ d : t < 60 ? (bb & c) | (bb & d) | (c & d) : bb ^ c ^ d;
      const k = t < 20 ? 0x5a827999 : t < 40 ? 0x6ed9eba1 : t < 60 ? 0x8f1bbcdc : 0xca62c1d6;
      const tmp = (rl(a, 5) + f + e + k + W[t]) | 0; e = d; d = c; c = rl(bb, 30); bb = a; a = tmp;
    }
    h0 = (h0 + a) | 0; h1 = (h1 + bb) | 0; h2 = (h2 + c) | 0; h3 = (h3 + d) | 0; h4 = (h4 + e) | 0;
  }
  return [h0, h1, h2, h3, h4].map(x => (x >>> 0).toString(16).padStart(8, "0")).join("").toUpperCase();
}
const hexTexto = s => Array.from(new TextEncoder().encode(s), b => b.toString(16).padStart(2, "0")).join("");

// ---------- endereços ----------
function ws(cfg, mod, servico) {
  const S = G.SEFAZ, a = S.aut[String(mod)][cfg.uf];
  if (!a) throw new Error("Estado (UF) da loja não configurado.");
  const u = S.ws[String(mod)][a][String(cfg.amb)][servico];
  if (!u) throw new Error("Este serviço não existe para o seu estado.");
  return u;
}
const SERV = {
  aut: ["NFeAutorizacao4", "nfeAutorizacaoLote"], ret: ["NFeRetAutorizacao4", "nfeRetAutorizacaoLote"],
  status: ["NFeStatusServico4", "nfeStatusServicoNF"], cons: ["NFeConsultaProtocolo4", "nfeConsultaNF"],
  evento: ["NFeRecepcaoEvento4", "nfeRecepcaoEvento"], inut: ["NFeInutilizacao4", "nfeInutilizacaoNF"],
};

// ---------- pendências da configuração ----------
function pendencias(cfg, mod) {
  const p = [];
  if (!cnpjOk(cfg.cnpj)) p.push("CNPJ da loja inválido ou não informado.");
  if (tx(cfg.razao).length < 2) p.push("Razão social não informada.");
  if (!(String(cfg.ie || "").trim().toUpperCase() === "ISENTO" || /^\d{2,14}$/.test(dig(cfg.ie)))) p.push("Inscrição estadual (IE) não informada.");
  if (!UFS[cfg.uf]) p.push("Estado (UF) não informado.");
  if (!tx(cfg.lgr) || !tx(cfg.nro) || !tx(cfg.bairro)) p.push("Endereço incompleto (rua, número e bairro).");
  if (!/^\d{7}$/.test(dig(cfg.cMun)) || (UFS[cfg.uf] && dig(cfg.cMun).slice(0, 2) !== String(UFS[cfg.uf]))) p.push("Código IBGE da cidade inválido (use “Buscar CEP”).");
  if (!tx(cfg.xMun)) p.push("Cidade não informada.");
  if (dig(cfg.cep).length !== 8) p.push("CEP inválido.");
  if (mod === 65 && +cfg.qrVer !== 3 && (!dig(cfg.cscId) || !String(cfg.csc || "").trim())) p.push("CSC da NFC-e (identificador e código) não informado. Ele é gerado no site da SEFAZ do seu estado.");
  if (!/^[567]\d{3}$/.test(dig(cfg.cfop))) p.push("CFOP padrão inválido (ex.: 5102).");
  if (!/^\d{8}$/.test(dig(cfg.ncm))) p.push("NCM padrão inválido (8 números).");
  if (!(simples(cfg) ? TRIB_SN : TRIB_RN).some(t => t[0] === cfg.trib)) p.push("Tributação padrão (CSOSN/CST) não combina com o regime.");
  return p;
}
const simples = cfg => +cfg.crt === 1 || +cfg.crt === 4;

// ---------- montagem ----------
/**
 * Monta a NF-e/NFC-e sem assinatura.
 * n = { mod, serie, nNF, cNF?, dhEmi?, tpEmis (1 normal, 9 contingência NFC-e), dhCont?, xJust?,
 *       itens:[{cProd,gtin,nome,ncm,cest,cfop,orig,trib,un,qtd,preco(centavos)}], desconto(centavos),
 *       pags:[{forma,valor}], troco(centavos), dest?:{doc,nome,email,ie,indIE,lgr,nro,cpl,bairro,cMun,xMun,uf,cep,fone}, infCpl? }
 */
function montar(cfg, n) {
  const mod = +n.mod, nfce = mod === 65, homolog = +cfg.amb !== 1, sn = simples(cfg);
  const cUF = UFS[cfg.uf], dh = n.dhEmi || dataHora(), serie = +n.serie, nNF = +n.nNF, tpEmis = +(n.tpEmis || 1);
  const cnpj = alnum(cfg.cnpj), dest = n.dest || null, docDest = dest ? alnum(dest.doc) : "";
  const outroEstado = !nfce && dest && UFS[dest.uf] && dest.uf !== cfg.uf;
  const contribuinte = !nfce && dest && +dest.indIE === 1;
  let cNF = n.cNF && /^\d{8}$/.test(n.cNF) ? n.cNF : "";
  while (!cNF || cNF === String(nNF).padStart(8, "0")) cNF = String(10000000 + Math.floor(Math.random() * 89999999));
  const c43 = `${cUF}${dh.slice(2, 4)}${dh.slice(5, 7)}${cnpj}${String(mod).padStart(2, "0")}${String(serie).padStart(3, "0")}${String(nNF).padStart(9, "0")}${tpEmis}${cNF}`;
  const cDV = dvChave(c43), chave = c43 + cDV;

  let ide = tag("cUF", cUF) + tag("cNF", cNF) + tag("natOp", tx(cfg.natOp || "VENDA DE MERCADORIA", 60)) + tag("mod", mod) + tag("serie", serie) + tag("nNF", nNF) + tag("dhEmi", dh);
  if (!nfce) ide += tag("dhSaiEnt", dh);
  ide += tag("tpNF", 1) + tag("idDest", outroEstado ? 2 : 1) + tag("cMunFG", dig(cfg.cMun)) + tag("tpImp", nfce ? 4 : 1) + tag("tpEmis", tpEmis) + tag("cDV", cDV)
    + tag("tpAmb", homolog ? 2 : 1) + tag("finNFe", 1) + tag("indFinal", contribuinte ? 0 : 1) + tag("indPres", 1);
  ide += tag("indIntermed", 0);
  ide += tag("procEmi", 0) + tag("verProc", tx("Natalia Modas " + (cfg.versao || ""), 20));
  if (tpEmis !== 1) ide += tag("dhCont", n.dhCont || dh) + tag("xJust", tx(n.xJust || "SEM COMUNICACAO COM A SEFAZ NO MOMENTO DA VENDA", 256));

  const fone = dig(cfg.fone);
  const emit = tag("CNPJ", cnpj) + tag("xNome", tx(cfg.razao, 60)) + opt("xFant", tx(cfg.fantasia, 60))
    + tag("enderEmit", tag("xLgr", tx(cfg.lgr, 60)) + tag("nro", tx(cfg.nro, 60)) + opt("xCpl", tx(cfg.cpl, 60)) + tag("xBairro", tx(cfg.bairro, 60))
      + tag("cMun", dig(cfg.cMun)) + tag("xMun", tx(cfg.xMun, 60)) + tag("UF", cfg.uf) + tag("CEP", dig(cfg.cep)) + tag("cPais", 1058) + tag("xPais", "BRASIL")
      + (fone.length >= 6 && fone.length <= 14 ? tag("fone", fone) : ""))
    + tag("IE", String(cfg.ie).trim().toUpperCase() === "ISENTO" ? "ISENTO" : dig(cfg.ie)) + tag("CRT", +cfg.crt);

  let destXml = "";
  if (dest && (docDest || !nfce)) {
    let d = docDest.length === 14 ? tag("CNPJ", docDest) : tag("CPF", docDest);
    const nome = homolog ? HOMOLOG_DEST : tx(dest.nome, 60);
    if (nome) d += tag("xNome", nome);
    if (!nfce) {
      const df = dig(dest.fone);
      d += tag("enderDest", tag("xLgr", tx(dest.lgr, 60)) + tag("nro", tx(dest.nro || "S/N", 60)) + opt("xCpl", tx(dest.cpl, 60)) + tag("xBairro", tx(dest.bairro, 60))
        + tag("cMun", dig(dest.cMun)) + tag("xMun", tx(dest.xMun, 60)) + tag("UF", dest.uf) + opt("CEP", dig(dest.cep)) + tag("cPais", 1058) + tag("xPais", "BRASIL")
        + (df.length >= 6 && df.length <= 14 ? tag("fone", df) : ""));
    }
    const ind = nfce ? 9 : +dest.indIE || 9;
    d += tag("indIEDest", ind);
    if (!nfce && ind === 1) d += tag("IE", dig(dest.ie));
    if (/^[^@\s]+@[^@\s]+\.[^@\s]+$/.test(String(dest.email || "").trim())) d += tag("email", tx(dest.email, 60));
    destXml = tag("dest", d);
  }

  // itens e impostos
  const brutos = n.itens.map(i => Math.round(i.qtd * i.preco));
  const descs = ratear(Math.min(n.desconto || 0, brutos.reduce((a, b) => a + b, 0)), brutos);
  let det = "", vProd = 0, vDesc = 0, vBC = 0, vICMS = 0, vPIS = 0, vCOFINS = 0, vTrib = 0;
  n.itens.forEach((it, k) => {
    const bruto = brutos[k], desc = descs[k], liq = bruto - desc;
    vProd += bruto; vDesc += desc;
    const gtin = gtinOk(it.gtin) ? it.gtin : "SEM GTIN", un = tx(String(it.un || "UN").toUpperCase(), 6) || "UN";
    let cfop = dig(it.cfop || cfg.cfop);
    if (outroEstado && cfop[0] === "5") cfop = "6" + cfop.slice(1);
    if (!contribuinte && cfop === "6102" && outroEstado) cfop = "6108";
    const vUn = (it.preco / 100).toFixed(2);
    const prod = tag("cProd", tx(it.cProd, 60)) + tag("cEAN", gtin) + tag("xProd", homolog && k === 0 ? HOMOLOG_ITEM : tx(it.nome, 120))
      + tag("NCM", dig(it.ncm || cfg.ncm)) + opt("CEST", dig(it.cest)) + tag("CFOP", cfop) + tag("uCom", un) + tag("qCom", q4(it.qtd)) + tag("vUnCom", vUn)
      + tag("vProd", d2(bruto)) + tag("cEANTrib", gtin) + tag("uTrib", un) + tag("qTrib", q4(it.qtd)) + tag("vUnTrib", vUn)
      + (desc > 0 ? tag("vDesc", d2(desc)) : "") + tag("indTot", 1);
    const orig = String(it.orig ?? cfg.orig ?? 0), trib = String(it.trib || cfg.trib || (sn ? "102" : "00"));
    let icms;
    if (sn) {
      icms = trib === "500" ? tag("ICMSSN500", tag("orig", orig) + tag("CSOSN", "500"))
        : tag("ICMSSN102", tag("orig", orig) + tag("CSOSN", ["102", "103", "300", "400"].includes(trib) ? trib : "102"));
    } else if (trib === "40" || trib === "41") icms = tag("ICMS40", tag("orig", orig) + tag("CST", trib));
    else if (trib === "60") icms = tag("ICMS60", tag("orig", orig) + tag("CST", "60"));
    else {
      const v = Math.round(liq * (+cfg.aliqIcms || 0) / 100);
      vBC += liq; vICMS += v;
      icms = tag("ICMS00", tag("orig", orig) + tag("CST", "00") + tag("modBC", 3) + tag("vBC", d2(liq)) + tag("pICMS", pct(cfg.aliqIcms)) + tag("vICMS", d2(v)));
    }
    const cst = sn ? "99" : String(cfg.cstPis || "99");
    let pis, cof;
    if (cst === "01" || cst === "02") {
      const vp = Math.round(liq * (+cfg.aliqPis || 0) / 100), vc = Math.round(liq * (+cfg.aliqCofins || 0) / 100);
      vPIS += vp; vCOFINS += vc;
      pis = tag("PISAliq", tag("CST", cst) + tag("vBC", d2(liq)) + tag("pPIS", pct(cfg.aliqPis)) + tag("vPIS", d2(vp)));
      cof = tag("COFINSAliq", tag("CST", cst) + tag("vBC", d2(liq)) + tag("pCOFINS", pct(cfg.aliqCofins)) + tag("vCOFINS", d2(vc)));
    } else if (["04", "05", "06", "07", "08", "09"].includes(cst)) {
      pis = tag("PISNT", tag("CST", cst)); cof = tag("COFINSNT", tag("CST", cst));
    } else {
      const c = cst === "49" ? "49" : "99";
      pis = tag("PISOutr", tag("CST", c) + tag("vBC", "0.00") + tag("pPIS", "0.00") + tag("vPIS", "0.00"));
      cof = tag("COFINSOutr", tag("CST", c) + tag("vBC", "0.00") + tag("pCOFINS", "0.00") + tag("vCOFINS", "0.00"));
    }
    let vt = "";
    if (+cfg.pTrib > 0) { const t = Math.round(liq * +cfg.pTrib / 100); vTrib += t; vt = tag("vTotTrib", d2(t)) }
    det += `<det nItem="${k + 1}">` + tag("prod", prod) + tag("imposto", vt + tag("ICMS", icms) + tag("PIS", pis) + tag("COFINS", cof)) + "</det>";
  });
  const vNF = vProd - vDesc;
  const tot = tag("ICMSTot", tag("vBC", d2(vBC)) + tag("vICMS", d2(vICMS)) + tag("vICMSDeson", "0.00") + tag("vFCP", "0.00") + tag("vBCST", "0.00") + tag("vST", "0.00")
    + tag("vFCPST", "0.00") + tag("vFCPSTRet", "0.00") + tag("vProd", d2(vProd)) + tag("vFrete", "0.00") + tag("vSeg", "0.00") + tag("vDesc", d2(vDesc))
    + tag("vII", "0.00") + tag("vIPI", "0.00") + tag("vIPIDevol", "0.00") + tag("vPIS", d2(vPIS)) + tag("vCOFINS", d2(vCOFINS)) + tag("vOutro", "0.00") + tag("vNF", d2(vNF))
    + (vTrib > 0 ? tag("vTotTrib", d2(vTrib)) : ""));

  // pagamento: a soma dos pagamentos menos o troco tem que dar o valor da nota
  const pags = (n.pags && n.pags.length ? n.pags : [{ forma: "Dinheiro", valor: vNF }]).map(p => ({ ...p }));
  const somaP = pags.reduce((a, p) => a + p.valor, 0), troco = Math.max(0, n.troco || 0);
  if (somaP - troco !== vNF) pags[pags.length - 1].valor += vNF - (somaP - troco);
  let pag = "";
  for (const p of pags) {
    const t = tPag(p.forma, cfg);
    let x = tag("tPag", t);
    if (t === "99") x += tag("xPag", tx(p.forma || "Outros", 60));
    x += tag("vPag", d2(p.valor));
    if (["03", "04", "17"].includes(t)) x += tag("card", tag("tpIntegra", 2));
    pag += tag("detPag", x);
  }
  if (troco > 0) pag += tag("vTroco", d2(troco));

  const obs = [];
  if (sn) obs.push("DOCUMENTO EMITIDO POR ME OU EPP OPTANTE PELO SIMPLES NACIONAL.");
  if (vTrib > 0) obs.push(`Valor aproximado dos tributos: R$ ${(vTrib / 100).toFixed(2).replace(".", ",")} (${String(+cfg.pTrib).replace(".", ",")}%). Fonte: IBPT.`);
  if (String(cfg.infCpl || "").trim()) obs.push(cfg.infCpl.trim());
  if (String(n.infCpl || "").trim()) obs.push(n.infCpl.trim());

  let resp = "";
  const rc = alnum(cfg.respCnpj || cfg.cnpj);
  if (cnpjOk(rc)) {
    const rf = dig(cfg.respFone || cfg.fone);
    resp = tag("infRespTec", tag("CNPJ", rc) + tag("xContato", tx(cfg.respContato || cfg.razao, 60)) + tag("email", tx(cfg.respEmail || "contato@loja.com.br", 60))
      + tag("fone", rf.length >= 6 && rf.length <= 14 ? rf : "0000000000"));
  }

  const inf = `<infNFe Id="NFe${chave}" versao="4.00">` + tag("ide", ide) + tag("emit", emit) + destXml + det + tag("total", tot)
    + tag("transp", tag("modFrete", 9)) + tag("pag", pag) + (obs.length ? tag("infAdic", tag("infCpl", tx(obs.join(" "), 5000))) : "") + resp + "</infNFe>";
  return { xml: `<NFe xmlns="${NS}">${inf}</NFe>`, chave, cNF, mod, serie, nNF, dhEmi: dh, tpEmis, tpAmb: homolog ? 2 : 1, vNF, vDesc, vProd, vTrib, cUF };
}

function tPag(forma, cfg) {
  switch (forma) {
    case "Dinheiro": return "01";
    case "Crédito": return "03";
    case "Débito": return "04";
    case "Fiado": return "05";
    case "Pix": return String(cfg.tipoPix) === "17" ? "17" : "20";
    case "Transferência": return "18";
    case "Vale-presente": return "12";
    default: return "99";
  }
}

// ---------- QR Code da NFC-e ----------
/** Devolve { qrCode, urlChave }. digest: DigestValue da assinatura (precisa só em contingência v2). */
function qrCode(cfg, nf, digest, assinarTexto) {
  const S = G.SEFAZ, amb = String(cfg.amb === 1 || cfg.amb === "1" ? 1 : 2), base = S.qr[cfg.uf][amb], url = S.chave[amb][cfg.uf];
  const ver = +cfg.qrVer === 3 ? 3 : 2, sep = base.includes("?") ? "" : "?";
  let p;
  if (ver === 2) {
    const id = String(+dig(cfg.cscId) || 0), csc = String(cfg.csc || "").trim();
    if (nf.tpEmis === 1) { const s = `${nf.chave}|2|${amb}|${id}`; p = `${s}|${sha1(s + csc)}` }
    else { const s = `${nf.chave}|2|${amb}|${nf.dhEmi.slice(8, 10)}|${d2(nf.vNF)}|${hexTexto(digest)}|${id}`; p = `${s}|${sha1(s + csc)}` }
    return { qrCode: `${base}${sep}p=${p}`, urlChave: url };
  }
  if (nf.tpEmis === 1) return { qrCode: `${base}${sep}p=${nf.chave}|3|${amb}`, urlChave: url };
  // v3 em contingência: assinado com o certificado (feito pelo nativo)
  return Promise.resolve(assinarTexto).then(fn => {
    const doc = nf.docDest || "", tp = doc.length === 14 ? 1 : doc.length === 11 ? 2 : "";
    const s = `${nf.chave}|3|${amb}|${nf.dhEmi.slice(8, 10)}|${d2(nf.vNF)}|${tp}|${doc}`;
    return Promise.resolve(fn(s)).then(sig => ({ qrCode: `${base}${sep}p=${s}|${sig}`, urlChave: url }));
  });
}
/** Coloca o infNFeSupl entre o infNFe e a assinatura. */
function comSupl(xmlAssinado, q) {
  const i = xmlAssinado.indexOf("</infNFe>") + 9;
  return xmlAssinado.slice(0, i) + `<infNFeSupl><qrCode><![CDATA[${q.qrCode}]]></qrCode><urlChave>${tx(q.urlChave)}</urlChave></infNFeSupl>` + xmlAssinado.slice(i);
}

// ---------- mensagens ----------
const lote = (xmlNFe, idLote) => `<enviNFe xmlns="${NS}" versao="4.00"><idLote>${idLote}</idLote><indSinc>1</indSinc>${xmlNFe}</enviNFe>`;
const consRecibo = (amb, nRec) => `<consReciNFe xmlns="${NS}" versao="4.00"><tpAmb>${amb}</tpAmb><nRec>${nRec}</nRec></consReciNFe>`;
const status = cfg => `<consStatServ xmlns="${NS}" versao="4.00"><tpAmb>${+cfg.amb === 1 ? 1 : 2}</tpAmb><cUF>${UFS[cfg.uf]}</cUF><xServ>STATUS</xServ></consStatServ>`;
const consulta = (amb, chave) => `<consSitNFe xmlns="${NS}" versao="4.00"><tpAmb>${amb}</tpAmb><xServ>CONSULTAR</xServ><chNFe>${chave}</chNFe></consSitNFe>`;
/** Evento de cancelamento (110111). Assinar a tag infEvento. */
function cancelamento(cfg, nota, xJust, idLote) {
  const id = `ID110111${nota.chave}01`;
  return `<envEvento xmlns="${NS}" versao="1.00"><idLote>${idLote}</idLote><evento versao="1.00"><infEvento Id="${id}">`
    + tag("cOrgao", nota.chave.slice(0, 2)) + tag("tpAmb", nota.tpAmb) + tag("CNPJ", alnum(cfg.cnpj)) + tag("chNFe", nota.chave) + tag("dhEvento", dataHora())
    + tag("tpEvento", "110111") + tag("nSeqEvento", 1) + tag("verEvento", "1.00")
    + `<detEvento versao="1.00">` + tag("descEvento", "Cancelamento") + tag("nProt", nota.prot) + tag("xJust", tx(xJust, 255)) + "</detEvento></infEvento></evento></envEvento>";
}
/** Inutilização de numeração. Assinar a tag infInut. */
function inutilizacao(cfg, mod, serie, ini, fim, xJust) {
  const amb = +cfg.amb === 1 ? 1 : 2, cUF = UFS[cfg.uf], ano = String(new Date().getFullYear()).slice(2), cnpj = alnum(cfg.cnpj);
  const id = `ID${cUF}${ano}${cnpj}${String(mod).padStart(2, "0")}${String(serie).padStart(3, "0")}${String(ini).padStart(9, "0")}${String(fim).padStart(9, "0")}`;
  return `<inutNFe xmlns="${NS}" versao="4.00"><infInut Id="${id}">` + tag("tpAmb", amb) + tag("xServ", "INUTILIZAR") + tag("cUF", cUF) + tag("ano", ano)
    + tag("CNPJ", cnpj) + tag("mod", mod) + tag("serie", +serie) + tag("nNFIni", +ini) + tag("nNFFin", +fim) + tag("xJust", tx(xJust, 255)) + "</infInut></inutNFe>";
}

// ---------- respostas ----------
/** Primeiro conteúdo de <nome> (ignora prefixos de namespace). */
function val(xml, nome) { const m = new RegExp(`<(?:\\w+:)?${nome}(?:\\s[^>]*)?>([\\s\\S]*?)</(?:\\w+:)?${nome}>`).exec(xml || ""); return m ? m[1] : "" }
function bloco(xml, nome) { const m = new RegExp(`<(?:\\w+:)?${nome}[\\s>][\\s\\S]*?</(?:\\w+:)?${nome}>`).exec(xml || ""); return m ? m[0] : "" }
const desesc = s => String(s || "").replace(/&lt;/g, "<").replace(/&gt;/g, ">").replace(/&quot;/g, '"').replace(/&#39;|&apos;/g, "'").replace(/&amp;/g, "&");
/** Lê o retorno da autorização. status: autorizada | denegada | rejeitada | lote (consultar recibo depois) */
function lerAutorizacao(ret) {
  const cLote = val(ret, "cStat"), prot = bloco(ret, "protNFe");
  if (prot) {
    const c = val(prot, "cStat"), m = desesc(val(prot, "xMotivo"));
    const st = ["100", "150"].includes(c) ? "autorizada" : ["110", "301", "302", "303"].includes(c) ? "denegada" : "rejeitada";
    return { status: st, cStat: c, motivo: m, prot: val(prot, "nProt"), dhRecbto: val(prot, "dhRecbto"), protXml: prot };
  }
  if (cLote === "103") return { status: "lote", nRec: val(ret, "nRec"), cStat: cLote, motivo: desesc(val(ret, "xMotivo")) };
  return { status: "rejeitada", cStat: cLote, motivo: desesc(val(ret, "xMotivo")) || "Resposta inesperada da SEFAZ" };
}
const procNFe = (xmlNFe, protXml) => `<?xml version="1.0" encoding="UTF-8"?><nfeProc xmlns="${NS}" versao="4.00">${xmlNFe}${protXml.replace(/^<protNFe(?![^>]*xmlns)/, `<protNFe xmlns="${NS}"`)}</nfeProc>`;
function lerEvento(ret) {
  const r = bloco(ret, "retEvento"), c = val(r, "cStat") || val(ret, "cStat");
  return { ok: ["135", "136", "155"].includes(c), cStat: c, motivo: desesc(val(r, "xMotivo") || val(ret, "xMotivo")), prot: val(r, "nProt"), dh: val(r, "dhRegEvento"), retXml: r };
}
const procEvento = (eventoAssinado, retEvento) => {
  const ev = bloco(eventoAssinado, "evento").replace(/^<evento /, `<evento xmlns="${NS}" `);
  return `<?xml version="1.0" encoding="UTF-8"?><procEventoNFe xmlns="${NS}" versao="1.00">${ev}${retEvento.replace(/^<retEvento(?![^>]*xmlns)/, `<retEvento xmlns="${NS}"`)}</procEventoNFe>`;
};

// ---------- DANFE ----------
const R = c => (c / 100).toLocaleString("pt-BR", { style: "currency", currency: "BRL" });
const h = s => String(s ?? "").replace(/[&<>"]/g, c => ({ "&": "&amp;", "<": "&lt;", ">": "&gt;", '"': "&quot;" }[c]));
const fmtChave = c => String(c).replace(/(\d{4})/g, "$1 ").trim();
const fmtDoc = d => { d = alnum(d); return d.length === 14 ? `${d.slice(0, 2)}.${d.slice(2, 5)}.${d.slice(5, 8)}/${d.slice(8, 12)}-${d.slice(12)}` : d.length === 11 ? `${d.slice(0, 3)}.${d.slice(3, 6)}.${d.slice(6, 9)}-${d.slice(9)}` : d };
const dh = s => s ? new Date(s).toLocaleString("pt-BR") : "";
function qrSvg(texto, tam) {
  if (typeof G.qrcode !== "function") return "";
  const q = G.qrcode(0, "M"); q.addData(texto); q.make();
  const n = q.getModuleCount(); let p = "";
  for (let r = 0; r < n; r++) for (let c = 0; c < n; c++) if (q.isDark(r, c)) p += `M${c} ${r}h1v1h-1z`;
  return `<svg viewBox="-2 -2 ${n + 4} ${n + 4}" width="${tam}" height="${tam}" shape-rendering="crispEdges"><rect x="-2" y="-2" width="${n + 4}" height="${n + 4}" fill="#fff"/><path d="${p}" fill="#000"/></svg>`;
}
// Código de barras Code 128 (conjunto C, só números) para a chave de acesso no DANFE A4
const C128 = ["212222","222122","222221","121223","121322","131222","122213","122312","132212","221213","221312","231212","112232","122132","122231","113222","123122","123221","223211","221132","221231","213212","223112","312131","311222","321122","321221","312212","322112","322211","212123","212321","232121","111323","131123","131321","112313","132113","132311","211313","231113","231311","112133","112331","132131","113123","113321","133121","313121","211331","231131","213113","213311","213131","311123","311321","331121","312113","312311","332111","314111","221411","431111","111224","111422","121124","121421","141122","141221","112214","112412","122114","122411","142112","142211","241211","221114","413111","241112","134111","111242","121142","121241","114212","124112","124211","411212","421112","421211","212141","214121","412121","111143","111341","131141","114113","114311","411113","411311","113141","114131","311141","411131","211412","211214","211232","2331112"];
function barras(num, alt) {
  const cods = [105]; for (let i = 0; i < num.length; i += 2) cods.push(+num.slice(i, i + 2));
  let s = cods[0]; for (let i = 1; i < cods.length; i++) s += cods[i] * i; cods.push(s % 103); cods.push(106);
  let x = 10, r = "";
  for (const c of cods) { const p = C128[c]; for (let i = 0; i < p.length; i++) { const w = +p[i]; if (i % 2 === 0) r += `<rect x="${x}" y="0" width="${w}" height="${alt}"/>`; x += w } }
  return `<svg viewBox="0 0 ${x + 10} ${alt}" preserveAspectRatio="none" style="width:100%;height:${alt}px"><g fill="#000">${r}</g></svg>`;
}
/** Lê do XML o que o DANFE precisa. */
function dadosDanfe(xml) {
  const ide = bloco(xml, "ide"), emit = bloco(xml, "emit"), dest = bloco(xml, "dest"), tot = bloco(xml, "ICMSTot"), prot = bloco(xml, "protNFe");
  const itens = []; const re = /<det nItem="\d+">([\s\S]*?)<\/det>/g; let m;
  while ((m = re.exec(xml))) { const p = bloco(m[1], "prod"); itens.push({ c: desesc(val(p, "cProd")), n: desesc(val(p, "xProd")), ncm: val(p, "NCM"), cfop: val(p, "CFOP"), un: val(p, "uCom"), q: +val(p, "qCom"), vu: +val(p, "vUnCom"), vt: +val(p, "vProd"), vd: +val(p, "vDesc") || 0, cst: val(m[1], "CSOSN") || val(m[1], "CST"), orig: val(m[1], "orig") }) }
  const pags = []; const rp = /<detPag>([\s\S]*?)<\/detPag>/g;
  while ((m = rp.exec(xml))) pags.push({ t: val(m[1], "tPag"), x: desesc(val(m[1], "xPag")), v: +val(m[1], "vPag") });
  const en = bloco(emit, "enderEmit"), ed = bloco(dest, "enderDest");
  return {
    chave: (/Id="NFe(\d{44})"/.exec(xml) || [])[1] || "", mod: +val(ide, "mod"), serie: val(ide, "serie"), nNF: val(ide, "nNF"), dhEmi: val(ide, "dhEmi"), tpAmb: +val(ide, "tpAmb"), tpEmis: +val(ide, "tpEmis"), natOp: desesc(val(ide, "natOp")),
    emit: { nome: desesc(val(emit, "xNome")), fant: desesc(val(emit, "xFant")), cnpj: val(emit, "CNPJ"), ie: val(emit, "IE"), end: `${desesc(val(en, "xLgr"))}, ${desesc(val(en, "nro"))}${val(en, "xCpl") ? " " + desesc(val(en, "xCpl")) : ""} · ${desesc(val(en, "xBairro"))} · ${desesc(val(en, "xMun"))}/${val(en, "UF")} · CEP ${val(en, "CEP")}`, fone: val(en, "fone") },
    dest: dest ? { nome: desesc(val(dest, "xNome")), doc: val(dest, "CNPJ") || val(dest, "CPF"), ie: val(dest, "IE"), end: ed ? `${desesc(val(ed, "xLgr"))}, ${desesc(val(ed, "nro"))} · ${desesc(val(ed, "xBairro"))}` : "", mun: desesc(val(ed, "xMun")), uf: val(ed, "UF"), cep: val(ed, "CEP") } : null,
    tot: { vProd: +val(tot, "vProd"), vDesc: +val(tot, "vDesc"), vNF: +val(tot, "vNF"), vBC: +val(tot, "vBC"), vICMS: +val(tot, "vICMS"), vTrib: +val(tot, "vTotTrib") || 0, vPIS: +val(tot, "vPIS"), vCOFINS: +val(tot, "vCOFINS") },
    itens, pags, troco: +val(xml, "vTroco") || 0, infCpl: desesc(val(xml, "infCpl")),
    qr: (/<qrCode><!\[CDATA\[([\s\S]*?)\]\]><\/qrCode>/.exec(xml) || [])[1] || desesc(val(xml, "qrCode")), urlChave: desesc(val(xml, "urlChave")),
    prot: val(prot, "nProt"), dhProt: val(prot, "dhRecbto"),
  };
}
const NOME_PAG = { "01": "Dinheiro", "02": "Cheque", "03": "Cartão de crédito", "04": "Cartão de débito", "05": "Crédito loja", "10": "Vale alimentação", "11": "Vale refeição", "12": "Vale presente", "15": "Boleto", "16": "Depósito", "17": "PIX", "18": "Transferência", "20": "PIX", "90": "Sem pagamento", "99": "Outros" };
const R2 = v => v.toLocaleString("pt-BR", { style: "currency", currency: "BRL" });
const n2 = (v, c = 2) => Number(v).toLocaleString("pt-BR", { minimumFractionDigits: c, maximumFractionDigits: c });

/** DANFE NFC-e para bobina de 80 mm. cancelada: mostra a tarja. */
function danfeNFCe(xml, op = {}) {
  const d = dadosDanfe(xml), hom = d.tpAmb === 2, cont = d.tpEmis !== 1 && !d.prot;
  const qtd = d.itens.length;
  return `<div class="danfe nfce">
<div class="dc"><b>${h(d.emit.fant || d.emit.nome)}</b><br>${d.emit.fant ? h(d.emit.nome) + "<br>" : ""}CNPJ ${fmtDoc(d.emit.cnpj)} · IE ${h(d.emit.ie)}<br>${h(d.emit.end)}</div>
<div class="dc dt">DANFE NFC-e · Documento Auxiliar da Nota Fiscal de Consumidor Eletrônica</div>
${hom ? `<div class="dc dx">EMITIDA EM AMBIENTE DE HOMOLOGAÇÃO – SEM VALOR FISCAL</div>` : ""}
${op.cancelada ? `<div class="dc dx">NFC-e CANCELADA</div>` : ""}
<table class="di"><thead><tr><th>Cód.</th><th>Descrição</th><th class="n">Qtd</th><th>Un</th><th class="n">Vl unit</th><th class="n">Vl total</th></tr></thead><tbody>
${d.itens.map(i => `<tr><td>${h(i.c)}</td><td>${h(i.n)}</td><td class="n">${n2(i.q, i.q % 1 ? 3 : 0)}</td><td>${h(i.un)}</td><td class="n">${n2(i.vu)}</td><td class="n">${n2(i.vt)}</td></tr>`).join("")}
</tbody></table>
<table class="dt2"><tr><td>Qtde. total de itens</td><td class="n">${qtd}</td></tr><tr><td>Valor total R$</td><td class="n">${n2(d.tot.vProd)}</td></tr>
${d.tot.vDesc ? `<tr><td>Desconto R$</td><td class="n">${n2(d.tot.vDesc)}</td></tr>` : ""}<tr class="b"><td>Valor a pagar R$</td><td class="n">${n2(d.tot.vNF)}</td></tr>
<tr><td><b>Forma de pagamento</b></td><td class="n"><b>Valor pago R$</b></td></tr>
${d.pags.map(p => `<tr><td>${h(p.t === "99" && p.x ? p.x : NOME_PAG[p.t] || "Outros")}</td><td class="n">${n2(p.v)}</td></tr>`).join("")}
${d.troco ? `<tr><td>Troco R$</td><td class="n">${n2(d.troco)}</td></tr>` : ""}</table>
<div class="dc">Consulte pela chave de acesso em<br><b>${h(d.urlChave)}</b><br><span class="ch">${fmtChave(d.chave)}</span></div>
<div class="dc">${d.dest && d.dest.doc ? `CONSUMIDOR ${d.dest.doc.length === 14 ? "CNPJ" : "CPF"} ${fmtDoc(d.dest.doc)}${d.dest.nome && !hom ? " · " + h(d.dest.nome) : ""}` : "CONSUMIDOR NÃO IDENTIFICADO"}</div>
<div class="dc"><b>NFC-e nº ${String(d.nNF).padStart(9, "0").replace(/(\d{3})(?=\d)/g, "$1.")} · Série ${String(d.serie).padStart(3, "0")} · ${dh(d.dhEmi)}</b><br>
${cont ? `<b>EMITIDA EM CONTINGÊNCIA</b><br>Pendente de autorização` : d.prot ? `Protocolo de autorização: ${h(d.prot)}<br>Data de autorização: ${dh(d.dhProt)}` : ""}</div>
<div class="dc dq">${qrSvg(d.qr, 150)}</div>
${d.tot.vTrib ? `<div class="dc">Tributos totais incidentes (Lei Federal 12.741/2012): R$ ${n2(d.tot.vTrib)}</div>` : ""}
${d.infCpl ? `<div class="dc dp">${h(d.infCpl)}</div>` : ""}
</div>`;
}

/** DANFE da NF-e em folha A4 (retrato). */
function danfeNFe(xml, op = {}) {
  const d = dadosDanfe(xml), hom = d.tpAmb === 2, de = d.dest || {};
  const cx = (rot, v, cls = "") => `<div class="cx ${cls}"><span>${rot}</span><b>${v === undefined || v === "" ? "&nbsp;" : v}</b></div>`;
  return `<div class="danfe a4">
<div class="canhoto"><div class="cx g"><span>RECEBEMOS DE ${h(d.emit.nome)} OS PRODUTOS CONSTANTES DA NOTA FISCAL INDICADA AO LADO</span><b>&nbsp;</b></div>${cx("DATA DE RECEBIMENTO", "")}${cx("IDENTIFICAÇÃO E ASSINATURA DO RECEBEDOR", "", "g")}<div class="cx nf"><b>NF-e</b><b>Nº ${h(d.nNF)}</b><b>Série ${h(d.serie)}</b></div></div>
<div class="cab"><div class="emi"><b class="big">${h(d.emit.nome)}</b><br>${h(d.emit.end)}<br>${d.emit.fone ? "Fone " + h(d.emit.fone) : ""}</div>
<div class="tit"><b class="big">DANFE</b><br>Documento Auxiliar da Nota Fiscal Eletrônica<br>0 – Entrada<br>1 – Saída <span class="box">1</span><br><b>Nº ${String(d.nNF).padStart(9, "0").replace(/(\d{3})(?=\d)/g, "$1.")}</b><br><b>Série ${h(d.serie)}</b></div>
<div class="bar">${barras(d.chave, 46)}${cx("CHAVE DE ACESSO", `<span class="ch">${fmtChave(d.chave)}</span>`)}<div class="cx"><span>Consulta de autenticidade no portal nacional da NF-e www.nfe.fazenda.gov.br/portal ou no site da SEFAZ autorizadora</span></div></div></div>
<div class="lin">${cx("NATUREZA DA OPERAÇÃO", h(d.natOp), "g")}${cx("PROTOCOLO DE AUTORIZAÇÃO DE USO", d.prot ? h(d.prot) + " · " + dh(d.dhProt) : "")}</div>
<div class="lin">${cx("INSCRIÇÃO ESTADUAL", h(d.emit.ie))}${cx("INSC. ESTADUAL DO SUBST. TRIB.", "")}${cx("CNPJ", fmtDoc(d.emit.cnpj))}</div>
${hom ? `<div class="aviso">EMITIDA EM AMBIENTE DE HOMOLOGAÇÃO – SEM VALOR FISCAL</div>` : ""}${op.cancelada ? `<div class="aviso">NF-e CANCELADA</div>` : ""}
<h4>Destinatário / remetente</h4>
<div class="lin">${cx("NOME / RAZÃO SOCIAL", h(de.nome), "g")}${cx("CNPJ / CPF", fmtDoc(de.doc || ""))}${cx("DATA DA EMISSÃO", d.dhEmi ? new Date(d.dhEmi).toLocaleDateString("pt-BR") : "")}</div>
<div class="lin">${cx("ENDEREÇO", h(de.end), "g")}${cx("CEP", h(de.cep))}${cx("DATA DA SAÍDA", d.dhEmi ? new Date(d.dhEmi).toLocaleDateString("pt-BR") : "")}</div>
<div class="lin">${cx("MUNICÍPIO", h(de.mun), "g")}${cx("UF", h(de.uf))}${cx("INSCRIÇÃO ESTADUAL", h(de.ie))}${cx("HORA DA SAÍDA", d.dhEmi ? new Date(d.dhEmi).toLocaleTimeString("pt-BR") : "")}</div>
<h4>Pagamento</h4><div class="lin">${d.pags.map(p => cx(h(p.t === "99" && p.x ? p.x : NOME_PAG[p.t] || "Outros"), R2(p.v))).join("")}</div>
<h4>Cálculo do imposto</h4>
<div class="lin">${cx("BASE DE CÁLC. DO ICMS", n2(d.tot.vBC))}${cx("VALOR DO ICMS", n2(d.tot.vICMS))}${cx("BASE CÁLC. ICMS ST", "0,00")}${cx("VALOR DO ICMS ST", "0,00")}${cx("V. TOTAL PRODUTOS", n2(d.tot.vProd))}</div>
<div class="lin">${cx("VALOR DO FRETE", "0,00")}${cx("VALOR DO SEGURO", "0,00")}${cx("DESCONTO", n2(d.tot.vDesc))}${cx("OUTRAS DESPESAS", "0,00")}${cx("VALOR DO IPI", "0,00")}${cx("V. TOTAL DA NOTA", n2(d.tot.vNF))}</div>
<h4>Transportador / volumes transportados</h4><div class="lin">${cx("RAZÃO SOCIAL", "", "g")}${cx("FRETE", "9 – Sem frete")}</div>
<h4>Dados dos produtos / serviços</h4>
<table class="itens"><thead><tr><th>Código</th><th>Descrição</th><th>NCM</th><th>CST</th><th>CFOP</th><th>Un</th><th class="n">Qtd</th><th class="n">V. unit.</th><th class="n">V. desc.</th><th class="n">V. total</th></tr></thead><tbody>
${d.itens.map(i => `<tr><td>${h(i.c)}</td><td>${h(i.n)}</td><td>${h(i.ncm)}</td><td>${h(i.orig + i.cst)}</td><td>${h(i.cfop)}</td><td>${h(i.un)}</td><td class="n">${n2(i.q, 4)}</td><td class="n">${n2(i.vu)}</td><td class="n">${n2(i.vd)}</td><td class="n">${n2(i.vt)}</td></tr>`).join("")}
</tbody></table>
<h4>Dados adicionais</h4><div class="lin">${cx("INFORMAÇÕES COMPLEMENTARES", h(d.infCpl), "g alto")}${cx("RESERVADO AO FISCO", "", "alto")}</div>
</div>`;
}

const CSS_DANFE = `.danfe{color:#000;background:#fff;font:11px/1.35 Arial,Helvetica,sans-serif}
.danfe.nfce{max-width:76mm;margin:0 auto;font-size:10.5px}.danfe .dc{text-align:center;padding:5px 0;border-bottom:1px dashed #000;overflow-wrap:anywhere}.danfe .dt{font-weight:700}.danfe .dx{font-weight:700;font-size:12px}
.danfe table{width:100%;border-collapse:collapse}.danfe .di th{font-size:9.5px;text-align:left;border-bottom:1px solid #000}.danfe .di td{vertical-align:top;padding:2px 1px;font-size:10px}.danfe .n{text-align:right;white-space:nowrap}
.danfe .dt2{border-bottom:1px dashed #000}.danfe .dt2 td{padding:1px 0}.danfe .dt2 .b td{font-weight:700;font-size:12px}.danfe .ch{font-family:monospace;font-size:11px;letter-spacing:.5px}.danfe .dq svg{display:block;margin:4px auto}.danfe .dp{font-size:9.5px;text-align:left}
.danfe.a4{font-size:9px;width:100%}.danfe.a4 .cx{border:1px solid #000;padding:1px 4px;min-height:24px;flex:1;min-width:0}.danfe.a4 .cx span{display:block;font-size:6.5px;text-transform:uppercase}.danfe.a4 .cx b{font-size:9.5px;font-weight:600;overflow-wrap:anywhere}
.danfe.a4 .cx.g{flex:3}.danfe.a4 .alto{min-height:80px}.danfe.a4 .lin,.danfe.a4 .canhoto{display:flex;margin-top:-1px}.danfe.a4 .canhoto{border-bottom:1px dashed #000;padding-bottom:6px;margin-bottom:6px}.danfe.a4 .canhoto .nf{flex:0 0 90px;display:flex;flex-direction:column;align-items:center;justify-content:center}
.danfe.a4 .cab{display:grid;grid-template-columns:1.2fr .8fr 1.6fr;border:1px solid #000}.danfe.a4 .cab>div{padding:4px;border-right:1px solid #000}.danfe.a4 .cab>div:last-child{border:0;padding:4px}.danfe.a4 .big{font-size:13px}.danfe.a4 .tit{text-align:center}.danfe.a4 .box{border:1px solid #000;padding:0 5px}
.danfe.a4 h4{margin:6px 0 1px;font-size:8px;text-transform:uppercase}.danfe.a4 .itens th{font-size:7px;border:1px solid #000;padding:2px;text-align:left}.danfe.a4 .itens td{border-left:1px solid #000;border-right:1px solid #000;padding:2px;font-size:8.5px;vertical-align:top}.danfe.a4 .itens tbody tr:last-child td{border-bottom:1px solid #000}
.danfe.a4 .aviso{text-align:center;font-weight:700;font-size:13px;padding:6px;border:2px solid #000;margin-top:4px}`;

G.NF = { UFS, TRIB_SN, TRIB_RN, ORIGENS, NS, SERV, ws, montar, qrCode, comSupl, lote, consRecibo, status, consulta, cancelamento, inutilizacao, lerAutorizacao, procNFe, lerEvento, procEvento, val, bloco, desesc, danfeNFCe, danfeNFe, CSS_DANFE, pendencias, simples, cpfOk, cnpjOk, gtinOk, sha1, dataHora, fmtChave, fmtDoc, dig, alnum, dadosDanfe };
})(typeof window !== "undefined" ? window : globalThis);

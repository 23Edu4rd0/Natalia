// NF-e/NFC-e XML is built already in canonical form because the signature covers these exact bytes.
"use strict";
(function (G) {
const NS = "http://www.portalfiscal.inf.br/nfe";
const UFS = { AC: 12, AL: 27, AP: 16, AM: 13, BA: 29, CE: 23, DF: 53, ES: 32, GO: 52, MA: 21, MT: 51, MS: 50, MG: 31, PA: 15, PB: 25, PR: 41, PE: 26, PI: 22, RJ: 33, RN: 24, RS: 43, RO: 11, RR: 14, SC: 42, SP: 35, SE: 28, TO: 17 };
const TEST_ITEM = "NOTA FISCAL EMITIDA EM AMBIENTE DE HOMOLOGACAO - SEM VALOR FISCAL";
const TEST_RECIPIENT = "NF-E EMITIDA EM AMBIENTE DE HOMOLOGACAO - SEM VALOR FISCAL";
const TAX_SN = [["102", "102 · Tributada pelo Simples, sem crédito (mais comum)"], ["103", "103 · Isenção do ICMS no Simples por faixa de receita"], ["300", "300 · Imune"], ["400", "400 · Não tributada pelo Simples"], ["500", "500 · ICMS já cobrado por substituição tributária"]];
const TAX_RN = [["00", "00 · Tributada integralmente"], ["40", "40 · Isenta"], ["41", "41 · Não tributada"], ["60", "60 · ICMS cobrado antes por substituição tributária"]];
const ORIGINS = [["0", "0 · Nacional"], ["1", "1 · Importada direto"], ["2", "2 · Importada, comprada no Brasil"], ["3", "3 · Nacional com mais de 40% importado"], ["5", "5 · Nacional com até 40% importado"], ["8", "8 · Nacional com mais de 70% importado"]];

const dig = s => String(s ?? "").replace(/\D/g, "");
const alnum = s => String(s ?? "").replace(/[^0-9A-Za-z]/g, "").toUpperCase();
// Escaped exactly as canonical XML is, so the digest matches what SEFAZ recomputes.
function tx(s, n) {
  let t = String(s ?? "").replace(/[\u0000-\u001f\u007f]/g, " ").replace(/\s+/g, " ").trim();
  if (n && t.length > n) t = t.slice(0, n).trim();
  return t.replace(/&/g, "&amp;").replace(/</g, "&lt;").replace(/>/g, "&gt;");
}
const tag = (n, v) => `<${n}>${v}</${n}>`;
const opt = (n, v) => (v === undefined || v === null || v === "" ? "" : tag(n, v));
const d2 = c => (Math.round(c) / 100).toFixed(2);
const q4 = q => Number(q).toFixed(4);
const pct = p => Number(p || 0).toFixed(2);
function apportion(total, weights) {
  const r = weights.map(() => 0), sum = weights.reduce((a, b) => a + b, 0);
  if (total <= 0 || sum <= 0) return r;
  let used = 0;
  for (let i = 0; i < weights.length; i++) { r[i] = i === weights.length - 1 ? total - used : Math.floor(total * weights[i] / sum); used += r[i] }
  return r;
}
function dateTime(d) {
  d = d ? new Date(d) : new Date();
  const z = -d.getTimezoneOffset(), p = n => String(Math.abs(n)).padStart(2, "0");
  const l = new Date(d.getTime() + z * 6e4).toISOString().slice(0, 19);
  return `${l}${z >= 0 ? "+" : "-"}${p(Math.trunc(z / 60))}:${p(z % 60)}`;
}
function keyCheckDigit(c43) { let s = 0, p = 2; for (let i = c43.length - 1; i >= 0; i--) { s += +c43[i] * p; p = p === 9 ? 2 : p + 1 } const r = s % 11; return r < 2 ? 0 : 11 - r }
function cpfValid(c) { c = dig(c); if (c.length !== 11 || /^(\d)\1+$/.test(c)) return false; for (const n of [9, 10]) { let s = 0; for (let i = 0; i < n; i++) s += +c[i] * (n + 1 - i); if ((s * 10 % 11) % 10 !== +c[n]) return false } return true }
function cnpjValid(c) {
  c = alnum(c); if (c.length !== 14 || /^(\w)\1+$/.test(c) || !/^\d{2}$/.test(c.slice(12))) return false;
  const v = ch => ch.charCodeAt(0) - 48, calc = n => { let s = 0, p = 2; for (let i = n - 1; i >= 0; i--) { s += v(c[i]) * p; p = p === 9 ? 2 : p + 1 } const r = s % 11; return r < 2 ? 0 : 11 - r };
  return calc(12) === +c[12] && calc(13) === +c[13];
}
const gtinValid = g => { g = String(g || ""); if (!/^(\d{8}|\d{12}|\d{13}|\d{14})$/.test(g)) return false; let s = 0; const n = g.length; for (let i = 0; i < n - 1; i++) s += +g[i] * ((n - 1 - i) % 2 ? 3 : 1); return (10 - s % 10) % 10 === +g[n - 1] };

function sha1(msg) {
  const b = new TextEncoder().encode(msg), l = b.length, n = ((l + 8 >> 6) + 1) * 16, w = new Array(n).fill(0);
  for (let i = 0; i < l; i++) w[i >> 2] |= b[i] << (24 - (i % 4) * 8);
  w[l >> 2] |= 0x80 << (24 - (l % 4) * 8); w[n - 1] = l * 8;
  let h0 = 0x67452301, h1 = 0xefcdab89, h2 = 0x98badcfe, h3 = 0x10325476, h4 = 0xc3d2e1f0; const W = new Array(80);
  const rl = (x, c) => (x << c) | (x >>> (32 - c));
  for (let i = 0; i < n; i += 16) {
    let a = h0, b1 = h1, c = h2, d = h3, e = h4;
    for (let t = 0; t < 80; t++) {
      W[t] = t < 16 ? w[i + t] | 0 : rl(W[t - 3] ^ W[t - 8] ^ W[t - 14] ^ W[t - 16], 1);
      const f = t < 20 ? (b1 & c) | (~b1 & d) : t < 40 ? b1 ^ c ^ d : t < 60 ? (b1 & c) | (b1 & d) | (c & d) : b1 ^ c ^ d;
      const k = t < 20 ? 0x5a827999 : t < 40 ? 0x6ed9eba1 : t < 60 ? 0x8f1bbcdc : 0xca62c1d6;
      const tmp = (rl(a, 5) + f + e + k + W[t]) | 0; e = d; d = c; c = rl(b1, 30); b1 = a; a = tmp;
    }
    h0 = (h0 + a) | 0; h1 = (h1 + b1) | 0; h2 = (h2 + c) | 0; h3 = (h3 + d) | 0; h4 = (h4 + e) | 0;
  }
  return [h0, h1, h2, h3, h4].map(x => (x >>> 0).toString(16).padStart(8, "0")).join("").toUpperCase();
}
const hexText = s => Array.from(new TextEncoder().encode(s), b => b.toString(16).padStart(2, "0")).join("");

function ws(cfg, mod, service) {
  const S = G.SEFAZ, a = S.aut[String(mod)][cfg.uf];
  if (!a) throw new Error("Estado (UF) da loja não configurado.");
  const u = S.ws[String(mod)][a][String(cfg.amb)][service];
  if (!u) throw new Error("Este serviço não existe para o seu estado.");
  return u;
}
const SERV = {
  aut: ["NFeAutorizacao4", "nfeAutorizacaoLote"], ret: ["NFeRetAutorizacao4", "nfeRetAutorizacaoLote"],
  status: ["NFeStatusServico4", "nfeStatusServicoNF"], cons: ["NFeConsultaProtocolo4", "nfeConsultaNF"],
  evento: ["NFeRecepcaoEvento4", "nfeRecepcaoEvento"], inut: ["NFeInutilizacao4", "nfeInutilizacaoNF"],
};

function missingSetup(cfg, mod) {
  const p = [];
  if (!cnpjValid(cfg.cnpj)) p.push("CNPJ da loja inválido ou não informado.");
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
  if (!(isSimples(cfg) ? TAX_SN : TAX_RN).some(t => t[0] === cfg.trib)) p.push("Tributação padrão (CSOSN/CST) não combina com o regime.");
  return p;
}
const isSimples = cfg => +cfg.crt === 1 || +cfg.crt === 4;

function build(cfg, n) {
  const mod = +n.mod, nfce = mod === 65, testing = +cfg.amb !== 1, sn = isSimples(cfg);
  const cUF = UFS[cfg.uf], dh = n.dhEmi || dateTime(), series = +n.serie, nNF = +n.nNF, tpEmis = +(n.tpEmis || 1);
  const cnpj = alnum(cfg.cnpj), dest = n.dest || null, recipientDoc = dest ? alnum(dest.doc) : "";
  const otherState = !nfce && dest && UFS[dest.uf] && dest.uf !== cfg.uf;
  const taxpayer = !nfce && dest && +dest.indIE === 1;
  let cNF = n.cNF && /^\d{8}$/.test(n.cNF) ? n.cNF : "";
  while (!cNF || cNF === String(nNF).padStart(8, "0")) cNF = String(10000000 + Math.floor(Math.random() * 89999999));
  const c43 = `${cUF}${dh.slice(2, 4)}${dh.slice(5, 7)}${cnpj}${String(mod).padStart(2, "0")}${String(series).padStart(3, "0")}${String(nNF).padStart(9, "0")}${tpEmis}${cNF}`;
  const cDV = keyCheckDigit(c43), key = c43 + cDV;

  let ide = tag("cUF", cUF) + tag("cNF", cNF) + tag("natOp", tx(cfg.natOp || "VENDA DE MERCADORIA", 60)) + tag("mod", mod) + tag("serie", series) + tag("nNF", nNF) + tag("dhEmi", dh);
  if (!nfce) ide += tag("dhSaiEnt", dh);
  ide += tag("tpNF", 1) + tag("idDest", otherState ? 2 : 1) + tag("cMunFG", dig(cfg.cMun)) + tag("tpImp", nfce ? 4 : 1) + tag("tpEmis", tpEmis) + tag("cDV", cDV)
    + tag("tpAmb", testing ? 2 : 1) + tag("finNFe", 1) + tag("indFinal", taxpayer ? 0 : 1) + tag("indPres", 1);
  ide += tag("indIntermed", 0);
  ide += tag("procEmi", 0) + tag("verProc", tx("Natalia Modas " + (cfg.versao || ""), 20));
  if (tpEmis !== 1) ide += tag("dhCont", n.dhCont || dh) + tag("xJust", tx(n.xJust || "SEM COMUNICACAO COM A SEFAZ NO MOMENTO DA VENDA", 256));

  const phone = dig(cfg.fone);
  const emit = tag("CNPJ", cnpj) + tag("xNome", tx(cfg.razao, 60)) + opt("xFant", tx(cfg.fantasia, 60))
    + tag("enderEmit", tag("xLgr", tx(cfg.lgr, 60)) + tag("nro", tx(cfg.nro, 60)) + opt("xCpl", tx(cfg.cpl, 60)) + tag("xBairro", tx(cfg.bairro, 60))
      + tag("cMun", dig(cfg.cMun)) + tag("xMun", tx(cfg.xMun, 60)) + tag("UF", cfg.uf) + tag("CEP", dig(cfg.cep)) + tag("cPais", 1058) + tag("xPais", "BRASIL")
      + (phone.length >= 6 && phone.length <= 14 ? tag("fone", phone) : ""))
    + tag("IE", String(cfg.ie).trim().toUpperCase() === "ISENTO" ? "ISENTO" : dig(cfg.ie)) + tag("CRT", +cfg.crt);

  let destXml = "";
  if (dest && (recipientDoc || !nfce)) {
    let d = recipientDoc.length === 14 ? tag("CNPJ", recipientDoc) : tag("CPF", recipientDoc);
    const name = testing ? TEST_RECIPIENT : tx(dest.nome, 60);
    if (name) d += tag("xNome", name);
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

  const grossValues = n.itens.map(i => Math.round(i.qtd * i.preco));
  const discounts = apportion(Math.min(n.desconto || 0, grossValues.reduce((a, b) => a + b, 0)), grossValues);
  let det = "", vProd = 0, vDesc = 0, vBC = 0, vICMS = 0, vPIS = 0, vCOFINS = 0, vTrib = 0;
  n.itens.forEach((it, k) => {
    const gross = grossValues[k], desc = discounts[k], net = gross - desc;
    vProd += gross; vDesc += desc;
    const gtin = gtinValid(it.gtin) ? it.gtin : "SEM GTIN", unit = tx(String(it.un || "UN").toUpperCase(), 6) || "UN";
    let cfop = dig(it.cfop || cfg.cfop);
    if (otherState && cfop[0] === "5") cfop = "6" + cfop.slice(1);
    if (!taxpayer && cfop === "6102" && otherState) cfop = "6108";
    const vUn = (it.preco / 100).toFixed(2);
    const product = tag("cProd", tx(it.cProd, 60)) + tag("cEAN", gtin) + tag("xProd", testing && k === 0 ? TEST_ITEM : tx(it.nome, 120))
      + tag("NCM", dig(it.ncm || cfg.ncm)) + opt("CEST", dig(it.cest)) + tag("CFOP", cfop) + tag("uCom", unit) + tag("qCom", q4(it.qtd)) + tag("vUnCom", vUn)
      + tag("vProd", d2(gross)) + tag("cEANTrib", gtin) + tag("uTrib", unit) + tag("qTrib", q4(it.qtd)) + tag("vUnTrib", vUn)
      + (desc > 0 ? tag("vDesc", d2(desc)) : "") + tag("indTot", 1);
    const origin = String(it.orig ?? cfg.orig ?? 0), taxCode = String(it.trib || cfg.trib || (sn ? "102" : "00"));
    let icms;
    if (sn) {
      icms = taxCode === "500" ? tag("ICMSSN500", tag("orig", origin) + tag("CSOSN", "500"))
        : tag("ICMSSN102", tag("orig", origin) + tag("CSOSN", ["102", "103", "300", "400"].includes(taxCode) ? taxCode : "102"));
    } else if (taxCode === "40" || taxCode === "41") icms = tag("ICMS40", tag("orig", origin) + tag("CST", taxCode));
    else if (taxCode === "60") icms = tag("ICMS60", tag("orig", origin) + tag("CST", "60"));
    else {
      const v = Math.round(net * (+cfg.aliqIcms || 0) / 100);
      vBC += net; vICMS += v;
      icms = tag("ICMS00", tag("orig", origin) + tag("CST", "00") + tag("modBC", 3) + tag("vBC", d2(net)) + tag("pICMS", pct(cfg.aliqIcms)) + tag("vICMS", d2(v)));
    }
    const cst = sn ? "99" : String(cfg.cstPis || "99");
    let pis, cofins;
    if (cst === "01" || cst === "02") {
      const vPis = Math.round(net * (+cfg.aliqPis || 0) / 100), vCofins = Math.round(net * (+cfg.aliqCofins || 0) / 100);
      vPIS += vPis; vCOFINS += vCofins;
      pis = tag("PISAliq", tag("CST", cst) + tag("vBC", d2(net)) + tag("pPIS", pct(cfg.aliqPis)) + tag("vPIS", d2(vPis)));
      cofins = tag("COFINSAliq", tag("CST", cst) + tag("vBC", d2(net)) + tag("pCOFINS", pct(cfg.aliqCofins)) + tag("vCOFINS", d2(vCofins)));
    } else if (["04", "05", "06", "07", "08", "09"].includes(cst)) {
      pis = tag("PISNT", tag("CST", cst)); cofins = tag("COFINSNT", tag("CST", cst));
    } else {
      const c = cst === "49" ? "49" : "99";
      pis = tag("PISOutr", tag("CST", c) + tag("vBC", "0.00") + tag("pPIS", "0.00") + tag("vPIS", "0.00"));
      cofins = tag("COFINSOutr", tag("CST", c) + tag("vBC", "0.00") + tag("pCOFINS", "0.00") + tag("vCOFINS", "0.00"));
    }
    let vtTag = "";
    if (+cfg.pTrib > 0) { const t = Math.round(net * +cfg.pTrib / 100); vTrib += t; vtTag = tag("vTotTrib", d2(t)) }
    det += `<det nItem="${k + 1}">` + tag("prod", product) + tag("imposto", vtTag + tag("ICMS", icms) + tag("PIS", pis) + tag("COFINS", cofins)) + "</det>";
  });
  const vNF = vProd - vDesc;
  const tot = tag("ICMSTot", tag("vBC", d2(vBC)) + tag("vICMS", d2(vICMS)) + tag("vICMSDeson", "0.00") + tag("vFCP", "0.00") + tag("vBCST", "0.00") + tag("vST", "0.00")
    + tag("vFCPST", "0.00") + tag("vFCPSTRet", "0.00") + tag("vProd", d2(vProd)) + tag("vFrete", "0.00") + tag("vSeg", "0.00") + tag("vDesc", d2(vDesc))
    + tag("vII", "0.00") + tag("vIPI", "0.00") + tag("vIPIDevol", "0.00") + tag("vPIS", d2(vPIS)) + tag("vCOFINS", d2(vCOFINS)) + tag("vOutro", "0.00") + tag("vNF", d2(vNF))
    + (vTrib > 0 ? tag("vTotTrib", d2(vTrib)) : ""));

  // SEFAZ rejects a note unless payments minus change equal its total.
  const payments = (n.pags && n.pags.length ? n.pags : [{ forma: "Dinheiro", valor: vNF }]).map(p => ({ ...p }));
  const weightSum = payments.reduce((a, p) => a + p.valor, 0), change = Math.max(0, n.troco || 0);
  if (weightSum - change !== vNF) payments[payments.length - 1].valor += vNF - (weightSum - change);
  let payment = "";
  for (const p of payments) {
    const t = payType(p.forma, cfg);
    let x = tag("tPag", t);
    if (t === "99") x += tag("xPag", tx(p.forma || "Outros", 60));
    x += tag("vPag", d2(p.valor));
    if (["03", "04", "17"].includes(t)) x += tag("card", tag("tpIntegra", 2));
    payment += tag("detPag", x);
  }
  if (change > 0) payment += tag("vTroco", d2(change));

  const notes = [];
  if (sn) notes.push("DOCUMENTO EMITIDO POR ME OU EPP OPTANTE PELO SIMPLES NACIONAL.");
  if (vTrib > 0) notes.push(`Valor aproximado dos tributos: R$ ${(vTrib / 100).toFixed(2).replace(".", ",")} (${String(+cfg.pTrib).replace(".", ",")}%). Fonte: IBPT.`);
  if (String(cfg.infCpl || "").trim()) notes.push(cfg.infCpl.trim());
  if (String(n.infCpl || "").trim()) notes.push(n.infCpl.trim());

  let resp = "";
  const rc = alnum(cfg.respCnpj || cfg.cnpj);
  if (cnpjValid(rc)) {
    const respPhone = dig(cfg.respFone || cfg.fone);
    resp = tag("infRespTec", tag("CNPJ", rc) + tag("xContato", tx(cfg.respContato || cfg.razao, 60)) + tag("email", tx(cfg.respEmail || "contato@loja.com.br", 60))
      + tag("fone", respPhone.length >= 6 && respPhone.length <= 14 ? respPhone : "0000000000"));
  }

  const inf = `<infNFe Id="NFe${key}" versao="4.00">` + tag("ide", ide) + tag("emit", emit) + destXml + det + tag("total", tot)
    + tag("transp", tag("modFrete", 9)) + tag("pag", payment) + (notes.length ? tag("infAdic", tag("infCpl", tx(notes.join(" "), 5000))) : "") + resp + "</infNFe>";
  return { xml: `<NFe xmlns="${NS}">${inf}</NFe>`, chave: key, cNF, mod, serie: series, nNF, dhEmi: dh, tpEmis, tpAmb: testing ? 2 : 1, vNF, vDesc, vProd, vTrib, cUF };
}

function payType(method, cfg) {
  switch (method) {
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

// digest is only needed by offline (contingency) QR codes, version 2.
function qrCode(cfg, nf, digest, signText) {
  const S = G.SEFAZ, env = String(cfg.amb === 1 || cfg.amb === "1" ? 1 : 2), base = S.qr[cfg.uf][env], url = S.chave[env][cfg.uf];
  const view = +cfg.qrVer === 3 ? 3 : 2, sep = base.includes("?") ? "" : "?";
  let p;
  if (view === 2) {
    const id = String(+dig(cfg.cscId) || 0), csc = String(cfg.csc || "").trim();
    if (nf.tpEmis === 1) { const s = `${nf.chave}|2|${env}|${id}`; p = `${s}|${sha1(s + csc)}` }
    else { const s = `${nf.chave}|2|${env}|${nf.dhEmi.slice(8, 10)}|${d2(nf.vNF)}|${hexText(digest)}|${id}`; p = `${s}|${sha1(s + csc)}` }
    return { qrCode: `${base}${sep}p=${p}`, keyUrl: url };
  }
  if (nf.tpEmis === 1) return { qrCode: `${base}${sep}p=${nf.chave}|3|${env}`, keyUrl: url };
  // Offline v3 QR codes carry a signature, so they need the certificate.
  return Promise.resolve(signText).then(fn => {
    const doc = nf.docDest || "", tp = doc.length === 14 ? 1 : doc.length === 11 ? 2 : "";
    const s = `${nf.chave}|3|${env}|${nf.dhEmi.slice(8, 10)}|${d2(nf.vNF)}|${tp}|${doc}`;
    return Promise.resolve(fn(s)).then(sig => ({ qrCode: `${base}${sep}p=${s}|${sig}`, keyUrl: url }));
  });
}
// The schema requires infNFeSupl between infNFe and the signature.
function withSupplement(signedXml, q) {
  const i = signedXml.indexOf("</infNFe>") + 9;
  return signedXml.slice(0, i) + `<infNFeSupl><qrCode><![CDATA[${q.qrCode}]]></qrCode><urlChave>${tx(q.keyUrl)}</urlChave></infNFeSupl>` + signedXml.slice(i);
}

const batch = (xmlNFe, batchId) => `<enviNFe xmlns="${NS}" versao="4.00"><idLote>${batchId}</idLote><indSinc>1</indSinc>${xmlNFe}</enviNFe>`;
const receiptQuery = (env, nRec) => `<consReciNFe xmlns="${NS}" versao="4.00"><tpAmb>${env}</tpAmb><nRec>${nRec}</nRec></consReciNFe>`;
const status = cfg => `<consStatServ xmlns="${NS}" versao="4.00"><tpAmb>${+cfg.amb === 1 ? 1 : 2}</tpAmb><cUF>${UFS[cfg.uf]}</cUF><xServ>STATUS</xServ></consStatServ>`;
const statusQuery = (env, key) => `<consSitNFe xmlns="${NS}" versao="4.00"><tpAmb>${env}</tpAmb><xServ>CONSULTAR</xServ><chNFe>${key}</chNFe></consSitNFe>`;
function cancellation(cfg, note, xJust, batchId) {
  const id = `ID110111${note.chave}01`;
  return `<envEvento xmlns="${NS}" versao="1.00"><idLote>${batchId}</idLote><evento versao="1.00"><infEvento Id="${id}">`
    + tag("cOrgao", note.chave.slice(0, 2)) + tag("tpAmb", note.tpAmb) + tag("CNPJ", alnum(cfg.cnpj)) + tag("chNFe", note.chave) + tag("dhEvento", dateTime())
    + tag("tpEvento", "110111") + tag("nSeqEvento", 1) + tag("verEvento", "1.00")
    + `<detEvento versao="1.00">` + tag("descEvento", "Cancelamento") + tag("nProt", note.prot) + tag("xJust", tx(xJust, 255)) + "</detEvento></infEvento></evento></envEvento>";
}
function voidRange(cfg, mod, series, start, end, xJust) {
  const env = +cfg.amb === 1 ? 1 : 2, cUF = UFS[cfg.uf], year = String(new Date().getFullYear()).slice(2), cnpj = alnum(cfg.cnpj);
  const id = `ID${cUF}${year}${cnpj}${String(mod).padStart(2, "0")}${String(series).padStart(3, "0")}${String(start).padStart(9, "0")}${String(end).padStart(9, "0")}`;
  return `<inutNFe xmlns="${NS}" versao="4.00"><infInut Id="${id}">` + tag("tpAmb", env) + tag("xServ", "INUTILIZAR") + tag("cUF", cUF) + tag("ano", year)
    + tag("CNPJ", cnpj) + tag("mod", mod) + tag("serie", +series) + tag("nNFIni", +start) + tag("nNFFin", +end) + tag("xJust", tx(xJust, 255)) + "</infInut></inutNFe>";
}

// Namespace prefixes vary between states, so tags are matched without them.
function val(xml, name) { const m = new RegExp(`<(?:\\w+:)?${name}(?:\\s[^>]*)?>([\\s\\S]*?)</(?:\\w+:)?${name}>`).exec(xml || ""); return m ? m[1] : "" }
function block(xml, name) { const m = new RegExp(`<(?:\\w+:)?${name}[\\s>][\\s\\S]*?</(?:\\w+:)?${name}>`).exec(xml || ""); return m ? m[0] : "" }
const unescape = s => String(s || "").replace(/&lt;/g, "<").replace(/&gt;/g, ">").replace(/&quot;/g, '"').replace(/&#39;|&apos;/g, "'").replace(/&amp;/g, "&");
function readAuthorization(ret) {
  const cLote = val(ret, "cStat"), prot = block(ret, "protNFe");
  if (prot) {
    const c = val(prot, "cStat"), m = unescape(val(prot, "xMotivo"));
    const st = ["100", "150"].includes(c) ? "autorizada" : ["110", "301", "302", "303"].includes(c) ? "denegada" : "rejeitada";
    return { status: st, cStat: c, motivo: m, prot: val(prot, "nProt"), dhRecbto: val(prot, "dhRecbto"), protXml: prot };
  }
  if (cLote === "103") return { status: "lote", nRec: val(ret, "nRec"), cStat: cLote, motivo: unescape(val(ret, "xMotivo")) };
  return { status: "rejeitada", cStat: cLote, motivo: unescape(val(ret, "xMotivo")) || "Resposta inesperada da SEFAZ" };
}
const nfeProc = (xmlNFe, protXml) => `<?xml version="1.0" encoding="UTF-8"?><nfeProc xmlns="${NS}" versao="4.00">${xmlNFe}${protXml.replace(/^<protNFe(?![^>]*xmlns)/, `<protNFe xmlns="${NS}"`)}</nfeProc>`;
function readEvent(ret) {
  const r = block(ret, "retEvento"), c = val(r, "cStat") || val(ret, "cStat");
  return { ok: ["135", "136", "155"].includes(c), cStat: c, motivo: unescape(val(r, "xMotivo") || val(ret, "xMotivo")), prot: val(r, "nProt"), dh: val(r, "dhRegEvento"), retXml: r };
}
const eventProc = (signedEvent, eventResponse) => {
  const ev = block(signedEvent, "evento").replace(/^<evento /, `<evento xmlns="${NS}" `);
  return `<?xml version="1.0" encoding="UTF-8"?><procEventoNFe xmlns="${NS}" versao="1.00">${ev}${eventResponse.replace(/^<retEvento(?![^>]*xmlns)/, `<retEvento xmlns="${NS}"`)}</procEventoNFe>`;
};

const money = c => (c / 100).toLocaleString("pt-BR", { style: "currency", currency: "BRL" });
const h = s => String(s ?? "").replace(/[&<>"]/g, c => ({ "&": "&amp;", "<": "&lt;", ">": "&gt;", '"': "&quot;" }[c]));
const fmtKey = c => String(c).replace(/(\d{4})/g, "$1 ").trim();
const fmtDoc = d => { d = alnum(d); return d.length === 14 ? `${d.slice(0, 2)}.${d.slice(2, 5)}.${d.slice(5, 8)}/${d.slice(8, 12)}-${d.slice(12)}` : d.length === 11 ? `${d.slice(0, 3)}.${d.slice(3, 6)}.${d.slice(6, 9)}-${d.slice(9)}` : d };
const dh = s => s ? new Date(s).toLocaleString("pt-BR") : "";
function qrSvg(text, size) {
  if (typeof G.qrcode !== "function") return "";
  const q = G.qrcode(0, "M"); q.addData(text); q.make();
  const n = q.getModuleCount(); let p = "";
  for (let r = 0; r < n; r++) for (let c = 0; c < n; c++) if (q.isDark(r, c)) p += `M${c} ${r}h1v1h-1z`;
  return `<svg viewBox="-2 -2 ${n + 4} ${n + 4}" width="${size}" height="${size}" shape-rendering="crispEdges"><rect x="-2" y="-2" width="${n + 4}" height="${n + 4}" fill="#fff"/><path d="${p}" fill="#000"/></svg>`;
}
const C128 = ["212222","222122","222221","121223","121322","131222","122213","122312","132212","221213","221312","231212","112232","122132","122231","113222","123122","123221","223211","221132","221231","213212","223112","312131","311222","321122","321221","312212","322112","322211","212123","212321","232121","111323","131123","131321","112313","132113","132311","211313","231113","231311","112133","112331","132131","113123","113321","133121","313121","211331","231131","213113","213311","213131","311123","311321","331121","312113","312311","332111","314111","221411","431111","111224","111422","121124","121421","141122","141221","112214","112412","122114","122411","142112","142211","241211","221114","413111","241112","134111","111242","121142","121241","114212","124112","124211","411212","421112","421211","212141","214121","412121","111143","111341","131141","114113","114311","411113","411311","113141","114131","311141","411131","211412","211214","211232","2331112"];
function barcode(num, alt) {
  const codes = [105]; for (let i = 0; i < num.length; i += 2) codes.push(+num.slice(i, i + 2));
  let s = codes[0]; for (let i = 1; i < codes.length; i++) s += codes[i] * i; codes.push(s % 103); codes.push(106);
  let x = 10, r = "";
  for (const c of codes) { const p = C128[c]; for (let i = 0; i < p.length; i++) { const w = +p[i]; if (i % 2 === 0) r += `<rect x="${x}" y="0" width="${w}" height="${alt}"/>`; x += w } }
  return `<svg viewBox="0 0 ${x + 10} ${alt}" preserveAspectRatio="none" style="width:100%;height:${alt}px"><g fill="#000">${r}</g></svg>`;
}
function danfeData(xml) {
  const ide = block(xml, "ide"), emit = block(xml, "emit"), dest = block(xml, "dest"), tot = block(xml, "ICMSTot"), prot = block(xml, "protNFe");
  const items = []; const re = /<det nItem="\d+">([\s\S]*?)<\/det>/g; let m;
  while ((m = re.exec(xml))) { const p = block(m[1], "prod"); items.push({ c: unescape(val(p, "cProd")), n: unescape(val(p, "xProd")), ncm: val(p, "NCM"), cfop: val(p, "CFOP"), un: val(p, "uCom"), q: +val(p, "qCom"), vu: +val(p, "vUnCom"), vt: +val(p, "vProd"), vd: +val(p, "vDesc") || 0, cst: val(m[1], "CSOSN") || val(m[1], "CST"), orig: val(m[1], "orig") }) }
  const payments = []; const payRe = /<detPag>([\s\S]*?)<\/detPag>/g;
  while ((m = payRe.exec(xml))) payments.push({ t: val(m[1], "tPag"), x: unescape(val(m[1], "xPag")), v: +val(m[1], "vPag") });
  const emitAddr = block(emit, "enderEmit"), ed = block(dest, "enderDest");
  return {
    chave: (/Id="NFe(\d{44})"/.exec(xml) || [])[1] || "", mod: +val(ide, "mod"), serie: val(ide, "serie"), nNF: val(ide, "nNF"), dhEmi: val(ide, "dhEmi"), tpAmb: +val(ide, "tpAmb"), tpEmis: +val(ide, "tpEmis"), natOp: unescape(val(ide, "natOp")),
    emit: { nome: unescape(val(emit, "xNome")), fant: unescape(val(emit, "xFant")), cnpj: val(emit, "CNPJ"), ie: val(emit, "IE"), end: `${unescape(val(emitAddr, "xLgr"))}, ${unescape(val(emitAddr, "nro"))}${val(emitAddr, "xCpl") ? " " + unescape(val(emitAddr, "xCpl")) : ""} · ${unescape(val(emitAddr, "xBairro"))} · ${unescape(val(emitAddr, "xMun"))}/${val(emitAddr, "UF")} · CEP ${val(emitAddr, "CEP")}`, fone: val(emitAddr, "fone") },
    dest: dest ? { nome: unescape(val(dest, "xNome")), doc: val(dest, "CNPJ") || val(dest, "CPF"), ie: val(dest, "IE"), end: ed ? `${unescape(val(ed, "xLgr"))}, ${unescape(val(ed, "nro"))} · ${unescape(val(ed, "xBairro"))}` : "", mun: unescape(val(ed, "xMun")), uf: val(ed, "UF"), cep: val(ed, "CEP") } : null,
    tot: { vProd: +val(tot, "vProd"), vDesc: +val(tot, "vDesc"), vNF: +val(tot, "vNF"), vBC: +val(tot, "vBC"), vICMS: +val(tot, "vICMS"), vTrib: +val(tot, "vTotTrib") || 0, vPIS: +val(tot, "vPIS"), vCOFINS: +val(tot, "vCOFINS") },
    itens: items, pags: payments, troco: +val(xml, "vTroco") || 0, infCpl: unescape(val(xml, "infCpl")),
    qr: (/<qrCode><!\[CDATA\[([\s\S]*?)\]\]><\/qrCode>/.exec(xml) || [])[1] || unescape(val(xml, "qrCode")), keyUrl: unescape(val(xml, "urlChave")),
    prot: val(prot, "nProt"), dhProt: val(prot, "dhRecbto"),
  };
}
const PAY_NAME = { "01": "Dinheiro", "02": "Cheque", "03": "Cartão de crédito", "04": "Cartão de débito", "05": "Crédito loja", "10": "Vale alimentação", "11": "Vale refeição", "12": "Vale presente", "15": "Boleto", "16": "Depósito", "17": "PIX", "18": "Transferência", "20": "PIX", "90": "Sem pagamento", "99": "Outros" };
const money2 = v => v.toLocaleString("pt-BR", { style: "currency", currency: "BRL" });
const n2 = (v, c = 2) => Number(v).toLocaleString("pt-BR", { minimumFractionDigits: c, maximumFractionDigits: c });

function danfeNFCe(xml, op = {}) {
  const d = danfeData(xml), testing = d.tpAmb === 2, counts = d.tpEmis !== 1 && !d.prot;
  const qty = d.itens.length;
  return `<div class="danfe nfce">
<div class="dc"><b>${h(d.emit.fant || d.emit.nome)}</b><br>${d.emit.fant ? h(d.emit.nome) + "<br>" : ""}CNPJ ${fmtDoc(d.emit.cnpj)} · IE ${h(d.emit.ie)}<br>${h(d.emit.end)}</div>
<div class="dc dt">DANFE NFC-e · Documento Auxiliar da Nota Fiscal de Consumidor Eletrônica</div>
${testing ? `<div class="dc dx">EMITIDA EM AMBIENTE DE HOMOLOGAÇÃO – SEM VALOR FISCAL</div>` : ""}
${op.cancelada ? `<div class="dc dx">NFC-e CANCELADA</div>` : ""}
<table class="di"><thead><tr><th>Cód.</th><th>Descrição</th><th class="n">Qtd</th><th>Un</th><th class="n">Vl unit</th><th class="n">Vl total</th></tr></thead><tbody>
${d.itens.map(i => `<tr><td>${h(i.c)}</td><td>${h(i.n)}</td><td class="n">${n2(i.q, i.q % 1 ? 3 : 0)}</td><td>${h(i.un)}</td><td class="n">${n2(i.vu)}</td><td class="n">${n2(i.vt)}</td></tr>`).join("")}
</tbody></table>
<table class="dt2"><tr><td>Qtde. total de itens</td><td class="n">${qty}</td></tr><tr><td>Valor total R$</td><td class="n">${n2(d.tot.vProd)}</td></tr>
${d.tot.vDesc ? `<tr><td>Desconto R$</td><td class="n">${n2(d.tot.vDesc)}</td></tr>` : ""}<tr class="b"><td>Valor a pagar R$</td><td class="n">${n2(d.tot.vNF)}</td></tr>
<tr><td><b>Forma de pagamento</b></td><td class="n"><b>Valor pago R$</b></td></tr>
${d.pags.map(p => `<tr><td>${h(p.t === "99" && p.x ? p.x : PAY_NAME[p.t] || "Outros")}</td><td class="n">${n2(p.v)}</td></tr>`).join("")}
${d.troco ? `<tr><td>Troco R$</td><td class="n">${n2(d.troco)}</td></tr>` : ""}</table>
<div class="dc">Consulte pela chave de acesso em<br><b>${h(d.keyUrl)}</b><br><span class="ch">${fmtKey(d.chave)}</span></div>
<div class="dc">${d.dest && d.dest.doc ? `CONSUMIDOR ${d.dest.doc.length === 14 ? "CNPJ" : "CPF"} ${fmtDoc(d.dest.doc)}${d.dest.nome && !testing ? " · " + h(d.dest.nome) : ""}` : "CONSUMIDOR NÃO IDENTIFICADO"}</div>
<div class="dc"><b>NFC-e nº ${String(d.nNF).padStart(9, "0").replace(/(\d{3})(?=\d)/g, "$1.")} · Série ${String(d.serie).padStart(3, "0")} · ${dh(d.dhEmi)}</b><br>
${counts ? `<b>EMITIDA EM CONTINGÊNCIA</b><br>Pendente de autorização` : d.prot ? `Protocolo de autorização: ${h(d.prot)}<br>Data de autorização: ${dh(d.dhProt)}` : ""}</div>
<div class="dc dq">${qrSvg(d.qr, 150)}</div>
${d.tot.vTrib ? `<div class="dc">Tributos totais incidentes (Lei Federal 12.741/2012): R$ ${n2(d.tot.vTrib)}</div>` : ""}
${d.infCpl ? `<div class="dc dp">${h(d.infCpl)}</div>` : ""}
</div>`;
}

function danfeNFe(xml, op = {}) {
  const d = danfeData(xml), testing = d.tpAmb === 2, de = d.dest || {};
  const box = (label, v, cls = "") => `<div class="cx ${cls}"><span>${label}</span><b>${v === undefined || v === "" ? "&nbsp;" : v}</b></div>`;
  return `<div class="danfe a4">
<div class="stub"><div class="cx g"><span>RECEBEMOS DE ${h(d.emit.nome)} OS PRODUTOS CONSTANTES DA NOTA FISCAL INDICADA AO LADO</span><b>&nbsp;</b></div>${box("DATA DE RECEBIMENTO", "")}${box("IDENTIFICAÇÃO E ASSINATURA DO RECEBEDOR", "", "g")}<div class="cx nf"><b>NF-e</b><b>Nº ${h(d.nNF)}</b><b>Série ${h(d.serie)}</b></div></div>
<div class="head"><div class="emi"><b class="big">${h(d.emit.nome)}</b><br>${h(d.emit.end)}<br>${d.emit.fone ? "Fone " + h(d.emit.fone) : ""}</div>
<div class="title"><b class="big">DANFE</b><br>Documento Auxiliar da Nota Fiscal Eletrônica<br>0 – Entrada<br>1 – Saída <span class="box">1</span><br><b>Nº ${String(d.nNF).padStart(9, "0").replace(/(\d{3})(?=\d)/g, "$1.")}</b><br><b>Série ${h(d.serie)}</b></div>
<div class="bar">${barcode(d.chave, 46)}${box("CHAVE DE ACESSO", `<span class="ch">${fmtKey(d.chave)}</span>`)}<div class="cx"><span>Consulta de autenticidade no portal nacional da NF-e www.nfe.fazenda.gov.br/portal ou no site da SEFAZ autorizadora</span></div></div></div>
<div class="line">${box("NATUREZA DA OPERAÇÃO", h(d.natOp), "g")}${box("PROTOCOLO DE AUTORIZAÇÃO DE USO", d.prot ? h(d.prot) + " · " + dh(d.dhProt) : "")}</div>
<div class="line">${box("INSCRIÇÃO ESTADUAL", h(d.emit.ie))}${box("INSC. ESTADUAL DO SUBST. TRIB.", "")}${box("CNPJ", fmtDoc(d.emit.cnpj))}</div>
${testing ? `<div class="notice">EMITIDA EM AMBIENTE DE HOMOLOGAÇÃO – SEM VALOR FISCAL</div>` : ""}${op.cancelada ? `<div class="notice">NF-e CANCELADA</div>` : ""}
<h4>Destinatário / remetente</h4>
<div class="line">${box("NOME / RAZÃO SOCIAL", h(de.nome), "g")}${box("CNPJ / CPF", fmtDoc(de.doc || ""))}${box("DATA DA EMISSÃO", d.dhEmi ? new Date(d.dhEmi).toLocaleDateString("pt-BR") : "")}</div>
<div class="line">${box("ENDEREÇO", h(de.end), "g")}${box("CEP", h(de.cep))}${box("DATA DA SAÍDA", d.dhEmi ? new Date(d.dhEmi).toLocaleDateString("pt-BR") : "")}</div>
<div class="line">${box("MUNICÍPIO", h(de.mun), "g")}${box("UF", h(de.uf))}${box("INSCRIÇÃO ESTADUAL", h(de.ie))}${box("HORA DA SAÍDA", d.dhEmi ? new Date(d.dhEmi).toLocaleTimeString("pt-BR") : "")}</div>
<h4>Pagamento</h4><div class="line">${d.pags.map(p => box(h(p.t === "99" && p.x ? p.x : PAY_NAME[p.t] || "Outros"), money2(p.v))).join("")}</div>
<h4>Cálculo do imposto</h4>
<div class="line">${box("BASE DE CÁLC. DO ICMS", n2(d.tot.vBC))}${box("VALOR DO ICMS", n2(d.tot.vICMS))}${box("BASE CÁLC. ICMS ST", "0,00")}${box("VALOR DO ICMS ST", "0,00")}${box("V. TOTAL PRODUTOS", n2(d.tot.vProd))}</div>
<div class="line">${box("VALOR DO FRETE", "0,00")}${box("VALOR DO SEGURO", "0,00")}${box("DESCONTO", n2(d.tot.vDesc))}${box("OUTRAS DESPESAS", "0,00")}${box("VALOR DO IPI", "0,00")}${box("V. TOTAL DA NOTA", n2(d.tot.vNF))}</div>
<h4>Transportador / volumes transportados</h4><div class="line">${box("RAZÃO SOCIAL", "", "g")}${box("FRETE", "9 – Sem frete")}</div>
<h4>Dados dos produtos / serviços</h4>
<table class="items"><thead><tr><th>Código</th><th>Descrição</th><th>NCM</th><th>CST</th><th>CFOP</th><th>Un</th><th class="n">Qtd</th><th class="n">V. unit.</th><th class="n">V. desc.</th><th class="n">V. total</th></tr></thead><tbody>
${d.itens.map(i => `<tr><td>${h(i.c)}</td><td>${h(i.n)}</td><td>${h(i.ncm)}</td><td>${h(i.orig + i.cst)}</td><td>${h(i.cfop)}</td><td>${h(i.un)}</td><td class="n">${n2(i.q, 4)}</td><td class="n">${n2(i.vu)}</td><td class="n">${n2(i.vd)}</td><td class="n">${n2(i.vt)}</td></tr>`).join("")}
</tbody></table>
<h4>Dados adicionais</h4><div class="line">${box("INFORMAÇÕES COMPLEMENTARES", h(d.infCpl), "g alto")}${box("RESERVADO AO FISCO", "", "alto")}</div>
</div>`;
}

const CSS_DANFE = `.danfe{color:#000;background:#fff;font:11px/1.35 Arial,Helvetica,sans-serif}
.danfe.nfce{max-width:76mm;margin:0 auto;font-size:10.5px}.danfe .dc{text-align:center;padding:5px 0;border-bottom:1px dashed #000;overflow-wrap:anywhere}.danfe .dt{font-weight:700}.danfe .dx{font-weight:700;font-size:12px}
.danfe table{width:100%;border-collapse:collapse}.danfe .di th{font-size:9.5px;text-align:left;border-bottom:1px solid #000}.danfe .di td{vertical-align:top;padding:2px 1px;font-size:10px}.danfe .n{text-align:right;white-space:nowrap}
.danfe .dt2{border-bottom:1px dashed #000}.danfe .dt2 td{padding:1px 0}.danfe .dt2 .b td{font-weight:700;font-size:12px}.danfe .ch{font-family:monospace;font-size:11px;letter-spacing:.5px}.danfe .dq svg{display:block;margin:4px auto}.danfe .dp{font-size:9.5px;text-align:left}
.danfe.a4{font-size:9px;width:100%}.danfe.a4 .cx{border:1px solid #000;padding:1px 4px;min-height:24px;flex:1;min-width:0}.danfe.a4 .cx span{display:block;font-size:6.5px;text-transform:uppercase}.danfe.a4 .cx b{font-size:9.5px;font-weight:600;overflow-wrap:anywhere}
.danfe.a4 .cx.g{flex:3}.danfe.a4 .tall{min-height:80px}.danfe.a4 .line,.danfe.a4 .stub{display:flex;margin-top:-1px}.danfe.a4 .stub{border-bottom:1px dashed #000;padding-bottom:6px;margin-bottom:6px}.danfe.a4 .stub .nf{flex:0 0 90px;display:flex;flex-direction:column;align-items:center;justify-content:center}
.danfe.a4 .head{display:grid;grid-template-columns:1.2fr .8fr 1.6fr;border:1px solid #000}.danfe.a4 .head>div{padding:4px;border-right:1px solid #000}.danfe.a4 .head>div:last-child{border:0;padding:4px}.danfe.a4 .big{font-size:13px}.danfe.a4 .title{text-align:center}.danfe.a4 .box{border:1px solid #000;padding:0 5px}
.danfe.a4 h4{margin:6px 0 1px;font-size:8px;text-transform:uppercase}.danfe.a4 .items th{font-size:7px;border:1px solid #000;padding:2px;text-align:left}.danfe.a4 .items td{border-left:1px solid #000;border-right:1px solid #000;padding:2px;font-size:8.5px;vertical-align:top}.danfe.a4 .items tbody tr:last-child td{border-bottom:1px solid #000}
.danfe.a4 .notice{text-align:center;font-weight:700;font-size:13px;padding:6px;border:2px solid #000;margin-top:4px}`;

G.NF = { UFS, TAX_SN, TAX_RN, ORIGINS, NS, SERV, ws, build, qrCode, withSupplement, batch, receiptQuery, status, statusQuery, cancellation, voidRange, readAuthorization, nfeProc, readEvent, eventProc, val, block, unescape, danfeNFCe, danfeNFe, CSS_DANFE, missingSetup, isSimples, cpfValid, cnpjValid, gtinOk: gtinValid, sha1, dateTime, fmtKey, fmtDoc, dig, alnum, dadosDanfe: danfeData };
})(typeof window !== "undefined" ? window : globalThis);

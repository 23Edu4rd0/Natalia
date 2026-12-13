// Núcleo fiscal do app de computador: o mesmo que o Fiscal.kt faz no Android.
// Abre o certificado A1 (.pfx), assina o XML (RSA-SHA1, C14N) e conversa com a SEFAZ por HTTPS com o certificado do cliente.
"use strict";
const crypto = require("crypto"), https = require("https"), tls = require("tls");
const forge = require("node-forge");

class FiscalErro extends Error {}
class SemConexao extends Error { constructor(msg, talvez = false) { super(msg); this.talvez = talvez; } }

/** Certificado digital A1 (.pfx com senha). */
function abrirCert(pfx, senha) {
  let p12;
  try {
    p12 = forge.pkcs12.pkcs12FromAsn1(forge.asn1.fromDer(forge.util.createBuffer(pfx.toString("binary"))), false, senha);
  } catch (e) {
    if (/password|mac|invalid/i.test(String(e && e.message))) throw new FiscalErro("Não foi possível abrir o certificado: a senha está errada ou o arquivo não é um certificado A1 (.pfx).");
    throw new FiscalErro("Este arquivo não é um certificado digital A1 válido.");
  }
  const chaves = [...(p12.getBags({ bagType: forge.pki.oids.pkcs8ShroudedKeyBag })[forge.pki.oids.pkcs8ShroudedKeyBag] || []),
    ...(p12.getBags({ bagType: forge.pki.oids.keyBag })[forge.pki.oids.keyBag] || [])];
  const k = chaves.find((b) => b.key);
  if (!k) throw new FiscalErro("Este arquivo não tem a chave privada. Use o certificado A1 completo (.pfx com senha).");
  const certs = (p12.getBags({ bagType: forge.pki.oids.certBag })[forge.pki.oids.certBag] || []).map((b) => b.cert).filter(Boolean);
  // o certificado da loja é o que tem a mesma chave pública da chave privada
  const mod = k.key.n.toString(16);
  const cert = certs.find((c) => c.publicKey && c.publicKey.n && c.publicKey.n.toString(16) === mod) || certs[0];
  if (!cert) throw new FiscalErro("Este arquivo não tem o certificado.");
  const cadeia = [cert, ...certs.filter((c) => c !== cert)];
  const der = Buffer.from(forge.asn1.toDer(forge.pki.certificateToAsn1(cert)).getBytes(), "binary");
  const chavePem = forge.pki.privateKeyToPem(k.key);
  const certPem = cadeia.map((c) => forge.pki.certificateToPem(c)).join("");
  const cn = (cert.subject.getField("CN") || {}).value || "";
  return {
    chave: crypto.createPrivateKey(chavePem), chavePem, certPem, der,
    titular: String(cn).split(":")[0].trim(),
    cnpj: cnpjDoCert(der, cn),
    validade: cert.validity.notAfter.getTime(),
  };
}
/** CNPJ: campo "outro nome" 2.16.76.1.3.3 ou o fim do nome (NOME:CNPJ). */
function cnpjDoCert(der, cn) {
  const oid = Buffer.from([0x06, 0x05, 0x60, 0x4c, 0x01, 0x03, 0x03]), i = der.indexOf(oid);
  if (i >= 0) { const m = /\d{14}/.exec(der.subarray(i + oid.length, i + oid.length + 40).toString("latin1")); if (m) return m[0]; }
  const m = /\d{14}/.exec(String(cn).split(":")[1] || "");
  return m ? m[0] : "";
}

const DS = "http://www.w3.org/2000/09/xmldsig#", C14N = "http://www.w3.org/TR/2001/REC-xml-c14n-20010315", NFE = "http://www.portalfiscal.inf.br/nfe";
const b64 = (b) => Buffer.from(b).toString("base64");

/** Assina o elemento [tag] (que tem atributo Id) e põe a assinatura logo depois dele. O XML já vem em forma canônica. */
function assinar(xml, tag, c) {
  const ini = xml.indexOf(`<${tag} `);
  if (ini < 0) throw new FiscalErro(`XML sem a tag ${tag}`);
  const fimTag = `</${tag}>`, f = xml.indexOf(fimTag, ini);
  if (f < 0) throw new FiscalErro(`XML sem o fim de ${tag}`);
  const fim = f + fimTag.length, elem = xml.slice(ini, fim), abertura = elem.slice(0, elem.indexOf(">"));
  const m = /\bId="([^"]+)"/.exec(abertura);
  if (!m) throw new FiscalErro(`A tag ${tag} não tem Id`);
  const canon = abertura.includes("xmlns=") ? elem : `<${tag} xmlns="${NFE}"` + elem.slice(tag.length + 1);
  const digest = b64(crypto.createHash("sha1").update(canon, "utf8").digest());
  const corpoSI = `<CanonicalizationMethod Algorithm="${C14N}"></CanonicalizationMethod><SignatureMethod Algorithm="${DS}rsa-sha1"></SignatureMethod>`
    + `<Reference URI="#${m[1]}"><Transforms><Transform Algorithm="${DS}enveloped-signature"></Transform><Transform Algorithm="${C14N}"></Transform></Transforms>`
    + `<DigestMethod Algorithm="${DS}sha1"></DigestMethod><DigestValue>${digest}</DigestValue></Reference>`;
  const valor = assinarTexto(`<SignedInfo xmlns="${DS}">${corpoSI}</SignedInfo>`, c);
  const sig = `<Signature xmlns="${DS}"><SignedInfo>${corpoSI}</SignedInfo><SignatureValue>${valor}</SignatureValue>`
    + `<KeyInfo><X509Data><X509Certificate>${b64(c.der)}</X509Certificate></X509Data></KeyInfo></Signature>`;
  return { xml: xml.slice(0, fim) + sig + xml.slice(fim), digest };
}
function assinarTexto(texto, c) { return b64(crypto.sign("RSA-SHA1", Buffer.from(texto, "utf8"), c.chave)); }

/** Envia [corpo] ao webservice da SEFAZ e devolve o conteúdo de nfeResultMsg. */
function enviar(c, raizes, url, servico, metodo, corpo, tempoMs = 30000) {
  const env = `<?xml version="1.0" encoding="utf-8"?><soap12:Envelope xmlns:xsi="http://www.w3.org/2001/XMLSchema-instance" xmlns:xsd="http://www.w3.org/2001/XMLSchema" xmlns:soap12="http://www.w3.org/2003/05/soap-envelope"><soap12:Body>`
    + `<nfeDadosMsg xmlns="http://www.portalfiscal.inf.br/nfe/wsdl/${servico}">${corpo}</nfeDadosMsg></soap12:Body></soap12:Envelope>`;
  const u = new URL(url);
  if (u.protocol !== "https:") return Promise.reject(new FiscalErro("Endereço da SEFAZ inválido."));
  return new Promise((res, rej) => {
    let conectou = false;
    const req = https.request({
      method: "POST", hostname: u.hostname, port: u.port || 443, path: u.pathname + u.search,
      key: c.chavePem, cert: c.certPem, ca: [...tls.rootCertificates, ...raizes],
      headers: { "Content-Type": `application/soap+xml; charset=utf-8; action="http://www.portalfiscal.inf.br/nfe/wsdl/${servico}/${metodo}"`, "Content-Length": Buffer.byteLength(env) },
      timeout: 15000,
    }, (r) => {
      const partes = [];
      r.on("data", (d) => partes.push(d));
      r.on("end", () => {
        const resp = Buffer.concat(partes).toString("utf8"), ini = resp.indexOf("<nfeResultMsg");
        if (ini >= 0) { const a = resp.indexOf(">", ini) + 1, b = resp.lastIndexOf("</nfeResultMsg>"); if (b > a) return res(resp.slice(a, b)); }
        const falha = /<(?:\w+:)?Text[^>]*>([^<]+)</.exec(resp);
        rej(new FiscalErro(`A SEFAZ respondeu com erro ${r.statusCode}${falha ? ": " + falha[1] : ""}.`));
      });
    });
    // conexão reaproveitada (keep-alive) já está pronta; nova, espera o TLS terminar
    req.on("socket", (s) => { const pronto = () => { conectou = true; req.setTimeout(tempoMs); }; if (s.connecting || s.pending) s.once("secureConnect", pronto); else pronto(); });
    req.on("timeout", () => req.destroy(Object.assign(new Error("tempo"), { code: "ETIMEDOUT" })));
    req.on("error", (e) => {
      const cod = e && e.code;
      if (cod === "ETIMEDOUT") rej(new SemConexao(conectou ? "A SEFAZ demorou demais para responder." : "Não foi possível conectar na SEFAZ.", conectou));
      else if (["ENOTFOUND", "EAI_AGAIN", "ECONNREFUSED", "ENETUNREACH", "EHOSTUNREACH", "ECONNRESET"].includes(cod)) rej(new SemConexao(cod === "ENOTFOUND" || cod === "EAI_AGAIN" ? "Sem internet ou o endereço da SEFAZ não respondeu." : "Não foi possível conectar na SEFAZ.", cod === "ECONNRESET" && conectou));
      else if (/certificate|SSL|TLS|handshake/i.test(String(e && e.message))) rej(new FiscalErro(`A conexão segura com a SEFAZ falhou (${e.message}). Confira se o certificado é da loja e está válido.`));
      else rej(new FiscalErro("Erro de comunicação com a SEFAZ: " + (e && e.message)));
    });
    req.end(env);
  });
}

module.exports = { FiscalErro, SemConexao, abrirCert, assinar, assinarTexto, enviar };

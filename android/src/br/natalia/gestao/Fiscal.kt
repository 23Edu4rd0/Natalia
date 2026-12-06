package br.natalia.gestao

// Núcleo fiscal (NF-e/NFC-e) sem dependências do Android, para poder ser testado no computador.
// O app monta o XML (em JavaScript); aqui ficam só as partes que precisam do certificado digital:
// abrir o .pfx, assinar o XML e conversar com a SEFAZ por HTTPS com o certificado do cliente.

import java.io.ByteArrayInputStream
import java.io.IOException
import java.net.SocketTimeoutException
import java.net.URL
import java.net.UnknownHostException
import java.security.KeyStore
import java.security.MessageDigest
import java.security.PrivateKey
import java.security.Signature
import java.security.cert.CertificateException
import java.security.cert.CertificateFactory
import java.security.cert.X509Certificate
import java.util.Base64
import javax.net.ssl.HttpsURLConnection
import javax.net.ssl.KeyManagerFactory
import javax.net.ssl.SSLContext
import javax.net.ssl.SSLException
import javax.net.ssl.TrustManagerFactory
import javax.net.ssl.X509TrustManager

class FiscalErro(msg: String) : Exception(msg)

/** Certificado digital A1 (.pfx com senha). */
class CertA1(pfx: ByteArray, val senha: String) {
    val chave: PrivateKey
    val cadeia: Array<X509Certificate>
    val cert: X509Certificate get() = cadeia[0]

    init {
        val ks = KeyStore.getInstance("PKCS12")
        try {
            ks.load(ByteArrayInputStream(pfx), senha.toCharArray())
        } catch (e: IOException) {
            throw FiscalErro("Não foi possível abrir o certificado: a senha está errada ou o arquivo não é um certificado A1 (.pfx).")
        } catch (e: CertificateException) {
            throw FiscalErro("Este arquivo não é um certificado digital A1 válido.")
        }
        val alias = ks.aliases().toList().firstOrNull { ks.isKeyEntry(it) }
            ?: throw FiscalErro("Este arquivo não tem a chave privada. Use o certificado A1 completo (.pfx com senha).")
        chave = ks.getKey(alias, senha.toCharArray()) as PrivateKey
        cadeia = (ks.getCertificateChain(alias) ?: arrayOf(ks.getCertificate(alias))).map { it as X509Certificate }.toTypedArray()
    }

    /** Nome do titular, sem o CNPJ que as certificadoras colocam depois de ":". */
    val titular: String get() {
        val cn = Regex("CN=([^,]+)").find(cert.subjectX500Principal.name)?.groupValues?.get(1) ?: ""
        return cn.substringBefore(":").trim()
    }

    /** CNPJ do certificado: vem no campo "outro nome" 2.16.76.1.3.3 ou no fim do nome (NOME:CNPJ). */
    val cnpj: String get() {
        runCatching {
            for (alt in cert.subjectAlternativeNames ?: emptyList()) {
                val v = alt[1] as? ByteArray ?: continue
                val oid = byteArrayOf(0x06, 0x05, 0x60, 0x4C, 0x01, 0x03, 0x03)
                val i = indice(v, oid)
                if (i >= 0) Regex("\\d{14}").find(String(v, i + oid.size, v.size - i - oid.size, Charsets.ISO_8859_1))?.let { return it.value }
            }
        }
        val cn = Regex("CN=([^,]+)").find(cert.subjectX500Principal.name)?.groupValues?.get(1) ?: ""
        return Regex("\\d{14}").find(cn.substringAfter(":", ""))?.value ?: ""
    }

    val validade: Long get() = cert.notAfter.time

    private fun indice(a: ByteArray, b: ByteArray): Int {
        outer@ for (i in 0..a.size - b.size) { for (j in b.indices) if (a[i + j] != b[j]) continue@outer; return i }
        return -1
    }
}

/** Assinatura XMLDSig (RSA-SHA1, C14N) no padrão da NF-e. O XML recebido já vem em forma canônica. */
object Assinador {
    private const val DS = "http://www.w3.org/2000/09/xmldsig#"
    private const val C14N = "http://www.w3.org/TR/2001/REC-xml-c14n-20010315"
    private const val NFE = "http://www.portalfiscal.inf.br/nfe"

    class Resultado(val xml: String, val digest: String)

    /** Assina o elemento [tag] (que tem atributo Id) e coloca a assinatura logo depois dele. */
    fun assinar(xml: String, tag: String, c: CertA1): Resultado {
        val ini = xml.indexOf("<$tag ")
        if (ini < 0) throw FiscalErro("XML sem a tag $tag")
        val fimTag = "</$tag>"
        val fim = xml.indexOf(fimTag, ini).also { if (it < 0) throw FiscalErro("XML sem o fim de $tag") } + fimTag.length
        val elem = xml.substring(ini, fim)
        val abertura = elem.substring(0, elem.indexOf('>'))
        val id = Regex("""\bId="([^"]+)"""").find(abertura)?.groupValues?.get(1) ?: throw FiscalErro("A tag $tag não tem Id")
        // forma canônica do pedaço assinado: herda a declaração do namespace da NF-e
        val canon = if (abertura.contains("xmlns=")) elem else "<$tag xmlns=\"$NFE\"" + elem.substring(tag.length + 1)
        val digest = b64(MessageDigest.getInstance("SHA-1").digest(canon.toByteArray(Charsets.UTF_8)))
        val corpoSI = "<CanonicalizationMethod Algorithm=\"$C14N\"></CanonicalizationMethod>" +
            "<SignatureMethod Algorithm=\"${DS}rsa-sha1\"></SignatureMethod>" +
            "<Reference URI=\"#$id\"><Transforms><Transform Algorithm=\"${DS}enveloped-signature\"></Transform>" +
            "<Transform Algorithm=\"$C14N\"></Transform></Transforms><DigestMethod Algorithm=\"${DS}sha1\"></DigestMethod>" +
            "<DigestValue>$digest</DigestValue></Reference>"
        val valor = assinarTexto("<SignedInfo xmlns=\"$DS\">$corpoSI</SignedInfo>", c)
        val assinatura = "<Signature xmlns=\"$DS\"><SignedInfo>$corpoSI</SignedInfo><SignatureValue>$valor</SignatureValue>" +
            "<KeyInfo><X509Data><X509Certificate>${b64(c.cert.encoded)}</X509Certificate></X509Data></KeyInfo></Signature>"
        return Resultado(xml.substring(0, fim) + assinatura + xml.substring(fim), digest)
    }

    /** RSA-SHA1 em Base64 (também usado no QR Code v3 da NFC-e em contingência). */
    fun assinarTexto(texto: String, c: CertA1): String {
        val s = Signature.getInstance("SHA1withRSA")
        s.initSign(c.chave)
        s.update(texto.toByteArray(Charsets.UTF_8))
        return b64(s.sign())
    }

    private fun b64(b: ByteArray) = Base64.getEncoder().encodeToString(b)
}

/** Cliente dos webservices da SEFAZ (SOAP 1.2 com certificado do cliente). */
class Sefaz(private val c: CertA1, raizes: List<X509Certificate>) {
    private val ssl: SSLContext = SSLContext.getInstance("TLS").apply {
        val ks = KeyStore.getInstance("PKCS12").apply { load(null, null); setKeyEntry("a1", c.chave, c.senha.toCharArray(), c.cadeia) }
        val kmf = KeyManagerFactory.getInstance(KeyManagerFactory.getDefaultAlgorithm()).apply { init(ks, c.senha.toCharArray()) }
        init(kmf.keyManagers, arrayOf(Confianca(raizes)), null)
    }

    /** Confia nas autoridades do aparelho e também nas raízes da ICP-Brasil (usadas por muitas SEFAZ). */
    private class Confianca(raizes: List<X509Certificate>) : X509TrustManager {
        private val sistema = tm(null)
        private val icp = tm(KeyStore.getInstance(KeyStore.getDefaultType()).apply {
            load(null, null); raizes.forEachIndexed { i, r -> setCertificateEntry("icp$i", r) }
        })
        private fun tm(ks: KeyStore?): X509TrustManager =
            TrustManagerFactory.getInstance(TrustManagerFactory.getDefaultAlgorithm()).apply { init(ks) }
                .trustManagers.filterIsInstance<X509TrustManager>().first()
        override fun checkClientTrusted(ch: Array<X509Certificate>, a: String) = sistema.checkClientTrusted(ch, a)
        override fun checkServerTrusted(ch: Array<X509Certificate>, a: String) {
            try { sistema.checkServerTrusted(ch, a) } catch (e: CertificateException) { icp.checkServerTrusted(ch, a) }
        }
        override fun getAcceptedIssuers() = sistema.acceptedIssuers + icp.acceptedIssuers
    }

    /** Envia [corpo] (XML sem declaração) ao [servico] e devolve o conteúdo de nfeResultMsg. */
    fun enviar(url: String, servico: String, metodo: String, corpo: String, tempoMs: Int = 30000): String {
        val env = "<?xml version=\"1.0\" encoding=\"utf-8\"?><soap12:Envelope xmlns:xsi=\"http://www.w3.org/2001/XMLSchema-instance\" " +
            "xmlns:xsd=\"http://www.w3.org/2001/XMLSchema\" xmlns:soap12=\"http://www.w3.org/2003/05/soap-envelope\"><soap12:Body>" +
            "<nfeDadosMsg xmlns=\"http://www.portalfiscal.inf.br/nfe/wsdl/$servico\">$corpo</nfeDadosMsg></soap12:Body></soap12:Envelope>"
        val con = URL(url).openConnection() as HttpsURLConnection
        try {
            con.sslSocketFactory = ssl.socketFactory
            con.connectTimeout = 15000
            con.readTimeout = tempoMs
            con.requestMethod = "POST"
            con.doOutput = true
            con.setRequestProperty("Content-Type", "application/soap+xml; charset=utf-8; action=\"http://www.portalfiscal.inf.br/nfe/wsdl/$servico/$metodo\"")
            con.outputStream.use { it.write(env.toByteArray(Charsets.UTF_8)) }
            val ok = con.responseCode in 200..299
            val resp = (if (ok) con.inputStream else con.errorStream)?.use { String(it.readBytes(), Charsets.UTF_8) } ?: ""
            val ini = resp.indexOf("<nfeResultMsg")
            if (ini >= 0) {
                val a = resp.indexOf('>', ini) + 1
                val b = resp.lastIndexOf("</nfeResultMsg>")
                if (b > a) return resp.substring(a, b)
            }
            val falha = Regex("<(?:\\w+:)?Text[^>]*>([^<]+)<").find(resp)?.groupValues?.get(1)
            throw FiscalErro("A SEFAZ respondeu com erro ${con.responseCode}${if (falha != null) ": $falha" else ""}.")
        } catch (e: UnknownHostException) {
            throw SemConexao("Sem internet ou o endereço da SEFAZ não respondeu.")
        } catch (e: SocketTimeoutException) {
            throw SemConexao("A SEFAZ demorou demais para responder.", true)
        } catch (e: SSLException) {
            throw FiscalErro("A conexão segura com a SEFAZ falhou (${e.message}). Confira se o certificado é da loja e está válido.")
        } catch (e: java.net.ConnectException) {
            throw SemConexao("Não foi possível conectar na SEFAZ.")
        } finally {
            con.disconnect()
        }
    }

    /** Falha de rede. [talvez]: o pedido pode ter chegado à SEFAZ (tempo esgotado), então vale consultar antes de repetir. */
    class SemConexao(msg: String, val talvez: Boolean = false) : Exception(msg)

    companion object {
        fun lerRaizes(pems: List<ByteArray>): List<X509Certificate> {
            val cf = CertificateFactory.getInstance("X.509")
            return pems.mapNotNull { runCatching { cf.generateCertificate(ByteArrayInputStream(it)) as X509Certificate }.getOrNull() }
        }
    }
}


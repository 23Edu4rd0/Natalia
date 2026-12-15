package br.natalia.gestao

// Kept free of Android APIs so it can be tested on a plain JVM.

import java.io.ByteArrayInputStream
import java.io.IOException
import java.net.ConnectException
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

class FiscalError(message: String) : Exception(message)

/** A1 certificate (.pfx + password). */
class Certificate(pfx: ByteArray, val password: String) {
    val key: PrivateKey
    val chain: Array<X509Certificate>
    val cert: X509Certificate get() = chain[0]

    init {
        val ks = KeyStore.getInstance("PKCS12")
        try {
            ks.load(ByteArrayInputStream(pfx), password.toCharArray())
        } catch (e: IOException) {
            throw FiscalError("Não foi possível abrir o certificado: a senha está errada ou o arquivo não é um certificado A1 (.pfx).")
        } catch (e: CertificateException) {
            throw FiscalError("Este arquivo não é um certificado digital A1 válido.")
        }
        val alias = ks.aliases().toList().firstOrNull { ks.isKeyEntry(it) }
            ?: throw FiscalError("Este arquivo não tem a chave privada. Use o certificado A1 completo (.pfx com senha).")
        key = ks.getKey(alias, password.toCharArray()) as PrivateKey
        chain = (ks.getCertificateChain(alias) ?: arrayOf(ks.getCertificate(alias))).map { it as X509Certificate }.toTypedArray()
    }

    private val commonName: String get() = Regex("CN=([^,]+)").find(cert.subjectX500Principal.name)?.groupValues?.get(1) ?: ""

    // Brazilian CAs append ":CNPJ" to the CN.
    val holder: String get() = commonName.substringBefore(":").trim()

    // ICP-Brasil puts the CNPJ in otherName 2.16.76.1.3.3; older certificates only have it in the CN.
    val cnpj: String get() {
        runCatching {
            val oid = byteArrayOf(0x06, 0x05, 0x60, 0x4C, 0x01, 0x03, 0x03)
            for (alt in cert.subjectAlternativeNames ?: emptyList()) {
                val v = alt[1] as? ByteArray ?: continue
                val i = indexOf(v, oid)
                if (i >= 0) Regex("\\d{14}").find(String(v, i + oid.size, v.size - i - oid.size, Charsets.ISO_8859_1))?.let { return it.value }
            }
        }
        return Regex("\\d{14}").find(commonName.substringAfter(":", ""))?.value ?: ""
    }

    val validUntil: Long get() = cert.notAfter.time

    private fun indexOf(a: ByteArray, b: ByteArray): Int {
        outer@ for (i in 0..a.size - b.size) { for (j in b.indices) if (a[i + j] != b[j]) continue@outer; return i }
        return -1
    }
}

/** NF-e XMLDSig (RSA-SHA1, C14N). The input XML is already canonical. */
object Signer {
    private const val DS = "http://www.w3.org/2000/09/xmldsig#"
    private const val C14N = "http://www.w3.org/TR/2001/REC-xml-c14n-20010315"
    private const val NFE = "http://www.portalfiscal.inf.br/nfe"

    class Result(val xml: String, val digest: String)

    /** Signs the element [tag] (which has an Id attribute) and places the signature right after it. */
    fun sign(xml: String, tag: String, c: Certificate): Result {
        val start = xml.indexOf("<$tag ")
        if (start < 0) throw FiscalError("XML sem a tag $tag")
        val closeTag = "</$tag>"
        val end = xml.indexOf(closeTag, start).also { if (it < 0) throw FiscalError("XML sem o fim de $tag") } + closeTag.length
        val elem = xml.substring(start, end)
        val opening = elem.substring(0, elem.indexOf('>'))
        val id = Regex("""\bId="([^"]+)"""").find(opening)?.groupValues?.get(1) ?: throw FiscalError("A tag $tag não tem Id")
        // A canonicalized subtree inherits the NF-e default namespace from its ancestors.
        val canon = if (opening.contains("xmlns=")) elem else "<$tag xmlns=\"$NFE\"" + elem.substring(tag.length + 1)
        val digest = b64(MessageDigest.getInstance("SHA-1").digest(canon.toByteArray(Charsets.UTF_8)))
        val signedInfo = "<CanonicalizationMethod Algorithm=\"$C14N\"></CanonicalizationMethod>" +
            "<SignatureMethod Algorithm=\"${DS}rsa-sha1\"></SignatureMethod>" +
            "<Reference URI=\"#$id\"><Transforms><Transform Algorithm=\"${DS}enveloped-signature\"></Transform>" +
            "<Transform Algorithm=\"$C14N\"></Transform></Transforms><DigestMethod Algorithm=\"${DS}sha1\"></DigestMethod>" +
            "<DigestValue>$digest</DigestValue></Reference>"
        val value = signText("<SignedInfo xmlns=\"$DS\">$signedInfo</SignedInfo>", c)
        val signature = "<Signature xmlns=\"$DS\"><SignedInfo>$signedInfo</SignedInfo><SignatureValue>$value</SignatureValue>" +
            "<KeyInfo><X509Data><X509Certificate>${b64(c.cert.encoded)}</X509Certificate></X509Data></KeyInfo></Signature>"
        return Result(xml.substring(0, end) + signature + xml.substring(end), digest)
    }

    /** Base64 RSA-SHA1; also used by the offline NFC-e QR code v3. */
    fun signText(text: String, c: Certificate): String {
        val s = Signature.getInstance("SHA1withRSA")
        s.initSign(c.key)
        s.update(text.toByteArray(Charsets.UTF_8))
        return b64(s.sign())
    }

    private fun b64(b: ByteArray) = Base64.getEncoder().encodeToString(b)
}

/** SEFAZ web services client (SOAP 1.2 with client certificate). */
class Sefaz(private val c: Certificate, roots: List<X509Certificate>) {
    private val ssl: SSLContext = SSLContext.getInstance("TLS").apply {
        val ks = KeyStore.getInstance("PKCS12").apply { load(null, null); setKeyEntry("a1", c.key, c.password.toCharArray(), c.chain) }
        val kmf = KeyManagerFactory.getInstance(KeyManagerFactory.getDefaultAlgorithm()).apply { init(ks, c.password.toCharArray()) }
        init(kmf.keyManagers, arrayOf(Trust(roots)), null)
    }

    // Several SEFAZ servers use ICP-Brasil certificates, which Android does not trust by default.
    private class Trust(roots: List<X509Certificate>) : X509TrustManager {
        private val system = manager(null)
        private val icp = manager(KeyStore.getInstance(KeyStore.getDefaultType()).apply {
            load(null, null); roots.forEachIndexed { i, r -> setCertificateEntry("icp$i", r) }
        })
        private fun manager(ks: KeyStore?): X509TrustManager =
            TrustManagerFactory.getInstance(TrustManagerFactory.getDefaultAlgorithm()).apply { init(ks) }
                .trustManagers.filterIsInstance<X509TrustManager>().first()
        override fun checkClientTrusted(ch: Array<X509Certificate>, a: String) = system.checkClientTrusted(ch, a)
        override fun checkServerTrusted(ch: Array<X509Certificate>, a: String) {
            try { system.checkServerTrusted(ch, a) } catch (e: CertificateException) { icp.checkServerTrusted(ch, a) }
        }
        override fun getAcceptedIssuers() = system.acceptedIssuers + icp.acceptedIssuers
    }

    /** Posts [body] (XML without declaration) and returns the content of nfeResultMsg. */
    fun send(url: String, service: String, method: String, body: String, timeoutMs: Int = 30000): String {
        val env = "<?xml version=\"1.0\" encoding=\"utf-8\"?><soap12:Envelope xmlns:xsi=\"http://www.w3.org/2001/XMLSchema-instance\" " +
            "xmlns:xsd=\"http://www.w3.org/2001/XMLSchema\" xmlns:soap12=\"http://www.w3.org/2003/05/soap-envelope\"><soap12:Body>" +
            "<nfeDadosMsg xmlns=\"http://www.portalfiscal.inf.br/nfe/wsdl/$service\">$body</nfeDadosMsg></soap12:Body></soap12:Envelope>"
        val con = URL(url).openConnection() as HttpsURLConnection
        try {
            con.sslSocketFactory = ssl.socketFactory
            con.connectTimeout = 15000
            con.readTimeout = timeoutMs
            con.requestMethod = "POST"
            con.doOutput = true
            con.setRequestProperty("Content-Type", "application/soap+xml; charset=utf-8; action=\"http://www.portalfiscal.inf.br/nfe/wsdl/$service/$method\"")
            con.outputStream.use { it.write(env.toByteArray(Charsets.UTF_8)) }
            val ok = con.responseCode in 200..299
            val resp = (if (ok) con.inputStream else con.errorStream)?.use { String(it.readBytes(), Charsets.UTF_8) } ?: ""
            val i = resp.indexOf("<nfeResultMsg")
            if (i >= 0) {
                val a = resp.indexOf('>', i) + 1
                val b = resp.lastIndexOf("</nfeResultMsg>")
                if (b > a) return resp.substring(a, b)
            }
            val fault = Regex("<(?:\\w+:)?Text[^>]*>([^<]+)<").find(resp)?.groupValues?.get(1)
            throw FiscalError("A SEFAZ respondeu com erro ${con.responseCode}${if (fault != null) ": $fault" else ""}.")
        } catch (e: UnknownHostException) {
            throw Offline("Sem internet ou o endereço da SEFAZ não respondeu.")
        } catch (e: SocketTimeoutException) {
            throw Offline("A SEFAZ demorou demais para responder.", true)
        } catch (e: SSLException) {
            throw FiscalError("A conexão segura com a SEFAZ falhou (${e.message}). Confira se o certificado é da loja e está válido.")
        } catch (e: ConnectException) {
            throw Offline("Não foi possível conectar na SEFAZ.")
        } finally {
            con.disconnect()
        }
    }

    /** [maybe]: the request may have reached SEFAZ (timeout), so the app must query before retrying. */
    class Offline(message: String, val maybe: Boolean = false) : Exception(message)

    companion object {
        fun readRoots(pems: List<ByteArray>): List<X509Certificate> {
            val cf = CertificateFactory.getInstance("X.509")
            return pems.mapNotNull { runCatching { cf.generateCertificate(ByteArrayInputStream(it)) as X509Certificate }.getOrNull() }
        }
    }
}

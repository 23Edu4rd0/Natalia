package br.natalia.gestao

import android.app.Activity
import android.content.Context
import android.content.Intent
import android.content.res.Configuration
import android.net.Uri
import android.os.Bundle
import android.print.PrintAttributes
import android.print.PrintManager
import android.security.keystore.KeyGenParameterSpec
import android.security.keystore.KeyProperties
import android.util.Base64
import android.view.View
import android.webkit.*
import org.json.JSONObject
import java.io.File
import java.security.KeyStore
import java.util.concurrent.Executors
import javax.crypto.Cipher
import javax.crypto.KeyGenerator
import javax.crypto.SecretKey
import javax.crypto.spec.GCMParameterSpec

class Principal : Activity() {
    private lateinit var web: WebView
    private var escolha: ValueCallback<Array<Uri>>? = null
    private var pendente: ByteArray? = null
    private val fila = Executors.newSingleThreadExecutor()

    override fun onCreate(estado: Bundle?) {
        super.onCreate(estado)
        cores(noturno())
        web = WebView(this).apply {
            settings.javaScriptEnabled = true
            settings.domStorageEnabled = true
            settings.allowFileAccess = true
            setBackgroundColor(if (noturno()) ESCURO else CLARO)
            addJavascriptInterface(Ponte(), "Android")
            webViewClient = object : WebViewClient() {
                override fun shouldOverrideUrlLoading(v: WebView, r: WebResourceRequest): Boolean {
                    if (r.url.scheme == "file") return false
                    externo(r.url.toString()); return true
                }
            }
            webChromeClient = object : WebChromeClient() {
                override fun onShowFileChooser(v: WebView, cb: ValueCallback<Array<Uri>>, p: FileChooserParams): Boolean {
                    escolha?.onReceiveValue(null)
                    escolha = cb
                    startActivityForResult(Intent(Intent.ACTION_OPEN_DOCUMENT).addCategory(Intent.CATEGORY_OPENABLE).setType("*/*"), ABRIR)
                    return true
                }
            }
        }
        setContentView(web)
        if (estado != null) web.restoreState(estado) else web.loadUrl("file:///android_asset/index.html")
    }

    override fun onSaveInstanceState(b: Bundle) { super.onSaveInstanceState(b); web.saveState(b) }

    @Deprecated("API antiga, mantida por compatibilidade")
    override fun onBackPressed() {
        // fecha a folha aberta no app antes de sair
        web.evaluateJavascript("(()=>{const d=[...document.querySelectorAll('dialog[open]')].pop();if(d){d.close();return 1}return 0})()") {
            if (it != "1") { if (web.canGoBack()) web.goBack() else super.onBackPressed() }
        }
    }

    private fun noturno() = (resources.configuration.uiMode and Configuration.UI_MODE_NIGHT_MASK) == Configuration.UI_MODE_NIGHT_YES

    /** Barras do sistema da mesma cor do app (clara ou escura). */
    @Suppress("DEPRECATION")
    private fun cores(escuro: Boolean) {
        window.statusBarColor = if (escuro) ESCURO else CLARO
        window.navigationBarColor = if (escuro) 0xFF1C1B20.toInt() else 0xFFFFFFFF.toInt()
        var f = window.decorView.systemUiVisibility and (View.SYSTEM_UI_FLAG_LIGHT_STATUS_BAR or View.SYSTEM_UI_FLAG_LIGHT_NAVIGATION_BAR).inv()
        if (!escuro) f = f or View.SYSTEM_UI_FLAG_LIGHT_STATUS_BAR or View.SYSTEM_UI_FLAG_LIGHT_NAVIGATION_BAR
        window.decorView.systemUiVisibility = f
    }

    private fun externo(url: String) = runCatching { startActivity(Intent(Intent.ACTION_VIEW, Uri.parse(url))) }

    private fun toast(t: String) = web.evaluateJavascript("toast(${JSONObject.quote(t)})", null)

    @Deprecated("API antiga, mantida por compatibilidade")
    override fun onActivityResult(req: Int, res: Int, data: Intent?) {
        val uri = data?.data.takeIf { res == RESULT_OK }
        when (req) {
            ABRIR -> { escolha?.onReceiveValue(uri?.let { arrayOf(it) }); escolha = null }
            SALVAR -> {
                val b = pendente ?: return
                pendente = null
                if (uri == null) return
                runCatching { contentResolver.openOutputStream(uri)!!.use { it.write(b) } }
                    .onSuccess { toast("Arquivo salvo") }.onFailure { toast("Não foi possível salvar") }
            }
        }
    }

    // ---------- certificado digital (fica só neste aparelho; a senha vai cifrada pelo Android Keystore) ----------
    private val pastaFiscal get() = File(filesDir, "fiscal").apply { mkdirs() }
    private var certCache: CertA1? = null
    private var sefazCache: Sefaz? = null

    private fun chaveSenha(): SecretKey {
        val ks = KeyStore.getInstance("AndroidKeyStore").apply { load(null) }
        (ks.getKey("natalia-cert", null) as? SecretKey)?.let { return it }
        return KeyGenerator.getInstance(KeyProperties.KEY_ALGORITHM_AES, "AndroidKeyStore").apply {
            init(KeyGenParameterSpec.Builder("natalia-cert", KeyProperties.PURPOSE_ENCRYPT or KeyProperties.PURPOSE_DECRYPT)
                .setBlockModes(KeyProperties.BLOCK_MODE_GCM).setEncryptionPaddings(KeyProperties.ENCRYPTION_PADDING_NONE).build())
        }.generateKey()
    }
    private fun cifrar(t: String): ByteArray {
        val c = Cipher.getInstance("AES/GCM/NoPadding").apply { init(Cipher.ENCRYPT_MODE, chaveSenha()) }
        return byteArrayOf(c.iv.size.toByte()) + c.iv + c.doFinal(t.toByteArray(Charsets.UTF_8))
    }
    private fun decifrar(b: ByteArray): String {
        val n = b[0].toInt()
        val c = Cipher.getInstance("AES/GCM/NoPadding").apply { init(Cipher.DECRYPT_MODE, chaveSenha(), GCMParameterSpec(128, b, 1, n)) }
        return String(c.doFinal(b, 1 + n, b.size - 1 - n), Charsets.UTF_8)
    }

    private fun cert(): CertA1 {
        certCache?.let { return it }
        val pfx = File(pastaFiscal, "cert.pfx"); val senha = File(pastaFiscal, "senha.bin")
        if (!pfx.exists() || !senha.exists()) throw FiscalErro("Escolha o certificado digital A1 em Ajustes › Nota fiscal.")
        val s = runCatching { decifrar(senha.readBytes()) }.getOrElse { throw FiscalErro("Não foi possível ler a senha guardada do certificado. Escolha o certificado de novo.") }
        return CertA1(pfx.readBytes(), s).also { certCache = it }
    }
    private fun sefaz(): Sefaz {
        sefazCache?.let { return it }
        val raizes = Sefaz.lerRaizes((assets.list("icp") ?: emptyArray()).map { n -> assets.open("icp/$n").use { it.readBytes() } })
        return Sefaz(cert(), raizes).also { sefazCache = it }
    }
    private fun info(c: CertA1) = JSONObject().put("titular", c.titular).put("cnpj", c.cnpj).put("validade", c.validade)

    /** Operações fiscais pedidas pelo app (rodam fora da tela, uma de cada vez). */
    private fun fiscal(op: String, d: JSONObject): Any? = when (op) {
        "certSalvar" -> {
            val bytes = Base64.decode(d.getString("pfx"), Base64.DEFAULT)
            val c = CertA1(bytes, d.getString("senha"))
            File(pastaFiscal, "cert.pfx").writeBytes(bytes)
            File(pastaFiscal, "senha.bin").writeBytes(cifrar(c.senha))
            certCache = c; sefazCache = null
            info(c)
        }
        "certInfo" -> if (File(pastaFiscal, "cert.pfx").exists()) runCatching { info(cert()) }.getOrNull() else null
        "certApagar" -> { File(pastaFiscal, "cert.pfx").delete(); File(pastaFiscal, "senha.bin").delete(); certCache = null; sefazCache = null; JSONObject() }
        "assinar" -> Assinador.assinar(d.getString("xml"), d.getString("tag"), cert()).let { JSONObject().put("xml", it.xml).put("digest", it.digest) }
        "assinarTexto" -> JSONObject().put("sig", Assinador.assinarTexto(d.getString("texto"), cert()))
        "soap" -> {
            val url = d.getString("url")
            if (!url.startsWith("https://")) throw FiscalErro("Endereço da SEFAZ inválido.")
            JSONObject().put("xml", sefaz().enviar(url, d.getString("servico"), d.getString("metodo"), d.getString("corpo"), d.optInt("tempo", 30000)))
        }
        "salvarXml" -> {
            val nome = d.getString("nome")
            if (!Regex("[0-9]{4}-[0-9]{2}/[A-Za-z0-9-]+\\.xml").matches(nome)) throw FiscalErro("Nome de arquivo inválido.")
            val f = File(File(getExternalFilesDir(null) ?: filesDir, "notas"), nome)
            f.parentFile?.mkdirs(); f.writeText(d.getString("xml")); JSONObject()
        }
        "compartilhar" -> {
            val nome = d.getString("nome")
            if (!Regex("[A-Za-z0-9._-]+").matches(nome)) throw FiscalErro("Nome de arquivo inválido.")
            val pasta = File(cacheDir, "compartilhar").apply { mkdirs(); listFiles()?.forEach { it.delete() } }
            File(pasta, nome).writeBytes(Base64.decode(d.getString("b64"), Base64.DEFAULT))
            val uri = Uri.parse("content://${Arquivos.AUTORIDADE}/$nome")
            val tipo = d.optString("tipo", "application/octet-stream")
            runOnUiThread {
                val i = Intent(Intent.ACTION_SEND).setType(tipo).putExtra(Intent.EXTRA_STREAM, uri).putExtra(Intent.EXTRA_SUBJECT, nome)
                    .addFlags(Intent.FLAG_GRANT_READ_URI_PERMISSION)
                startActivity(Intent.createChooser(i, "Enviar $nome").addFlags(Intent.FLAG_GRANT_READ_URI_PERMISSION))
            }
            JSONObject()
        }
        else -> throw FiscalErro("Operação desconhecida: $op")
    }

    private fun responder(id: Int, ok: Boolean, r: Any?) {
        val js = "window.__fx&&__fx($id,$ok,${if (r == null) "null" else r.toString()})"
        web.post { web.evaluateJavascript(js, null) }
    }

    inner class Ponte {
        @JavascriptInterface fun salvar(nome: String, texto: String, tipo: String?) = salvarBytes(nome, texto.toByteArray(Charsets.UTF_8), tipo)
        private fun salvarBytes(nome: String, b: ByteArray, tipo: String?) = runOnUiThread {
            pendente = b
            startActivityForResult(Intent(Intent.ACTION_CREATE_DOCUMENT).addCategory(Intent.CATEGORY_OPENABLE)
                .setType(if (tipo.isNullOrEmpty()) "*/*" else tipo).putExtra(Intent.EXTRA_TITLE, nome), SALVAR)
        }
        @JavascriptInterface fun abrir(url: String) = runOnUiThread { externo(url) }
        /** Lê um arquivo do app (ex.: o leitor do banco antigo), porque o WebView não busca file:// com fetch. */
        @JavascriptInterface fun ativo(nome: String): String? {
            if (nome.contains("..")) return null
            return runCatching { Base64.encodeToString(assets.open(nome).use { it.readBytes() }, Base64.NO_WRAP) }.getOrNull()
        }
        /** Backup diário automático na memória do app (guarda os 30 mais recentes). */
        @JavascriptInterface fun backupAuto(nome: String, texto: String) {
            if (!Regex("natalia-backup-[0-9-]+\\.json").matches(nome)) return
            runCatching {
                val pasta = File(getExternalFilesDir(null) ?: filesDir, "backups").apply { mkdirs() }
                File(pasta, nome).writeText(texto)
                pasta.listFiles { f -> f.name.startsWith("natalia-backup-") }?.sortedByDescending { it.name }?.drop(30)?.forEach { it.delete() }
            }
        }
        @JavascriptInterface fun imprimir() = runOnUiThread {
            (getSystemService(Context.PRINT_SERVICE) as PrintManager)
                .print("Natália Modas", web.createPrintDocumentAdapter("documento"), PrintAttributes.Builder().build())
        }
        @JavascriptInterface fun tema(escuro: Boolean) = runOnUiThread { cores(escuro); web.setBackgroundColor(if (escuro) ESCURO else CLARO) }
        @JavascriptInterface fun fiscal(id: Int, op: String, json: String) {
            fila.execute {
                try {
                    responder(id, true, fiscal(op, JSONObject(json)))
                } catch (e: Sefaz.SemConexao) {
                    responder(id, false, JSONObject().put("msg", e.message).put("semConexao", true).put("talvez", e.talvez))
                } catch (e: FiscalErro) {
                    responder(id, false, JSONObject().put("msg", e.message))
                } catch (e: Throwable) {
                    responder(id, false, JSONObject().put("msg", "Erro: ${e.message ?: e.javaClass.simpleName}"))
                }
            }
        }
    }

    companion object {
        const val SALVAR = 1; const val ABRIR = 2
        val CLARO = 0xFFF5F4F7.toInt(); val ESCURO = 0xFF121115.toInt()
    }
}

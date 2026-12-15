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

class MainActivity : Activity() {
    private lateinit var web: WebView
    private var chooser: ValueCallback<Array<Uri>>? = null
    private var pendingSave: ByteArray? = null
    // Single thread: fiscal calls share the cached certificate and must not interleave.
    private val worker = Executors.newSingleThreadExecutor()

    override fun onCreate(state: Bundle?) {
        super.onCreate(state)
        systemBars(isNight())
        web = WebView(this).apply {
            settings.javaScriptEnabled = true
            settings.domStorageEnabled = true
            settings.allowFileAccess = true
            setBackgroundColor(if (isNight()) DARK else LIGHT)
            addJavascriptInterface(Bridge(), "Android")
            webViewClient = object : WebViewClient() {
                override fun shouldOverrideUrlLoading(v: WebView, r: WebResourceRequest): Boolean {
                    if (r.url.scheme == "file") return false
                    openExternal(r.url.toString()); return true
                }
            }
            webChromeClient = object : WebChromeClient() {
                override fun onShowFileChooser(v: WebView, cb: ValueCallback<Array<Uri>>, p: FileChooserParams): Boolean {
                    chooser?.onReceiveValue(null)
                    chooser = cb
                    startActivityForResult(Intent(Intent.ACTION_OPEN_DOCUMENT).addCategory(Intent.CATEGORY_OPENABLE).setType("*/*"), OPEN)
                    return true
                }
            }
        }
        setContentView(web)
        if (state != null) web.restoreState(state) else web.loadUrl("file:///android_asset/index.html")
    }

    override fun onSaveInstanceState(b: Bundle) { super.onSaveInstanceState(b); web.saveState(b) }

    @Deprecated("kept for API 26")
    override fun onBackPressed() {
        // Back closes the open sheet first, like a native app would.
        web.evaluateJavascript("(()=>{const d=[...document.querySelectorAll('dialog[open]')].pop();if(d){d.close();return 1}return 0})()") {
            if (it != "1") { if (web.canGoBack()) web.goBack() else super.onBackPressed() }
        }
    }

    private fun isNight() = (resources.configuration.uiMode and Configuration.UI_MODE_NIGHT_MASK) == Configuration.UI_MODE_NIGHT_YES

    @Suppress("DEPRECATION")
    private fun systemBars(dark: Boolean) {
        window.statusBarColor = if (dark) DARK else LIGHT
        window.navigationBarColor = if (dark) 0xFF1C1B20.toInt() else 0xFFFFFFFF.toInt()
        var f = window.decorView.systemUiVisibility and (View.SYSTEM_UI_FLAG_LIGHT_STATUS_BAR or View.SYSTEM_UI_FLAG_LIGHT_NAVIGATION_BAR).inv()
        if (!dark) f = f or View.SYSTEM_UI_FLAG_LIGHT_STATUS_BAR or View.SYSTEM_UI_FLAG_LIGHT_NAVIGATION_BAR
        window.decorView.systemUiVisibility = f
    }

    private fun openExternal(url: String) = runCatching { startActivity(Intent(Intent.ACTION_VIEW, Uri.parse(url))) }

    private fun toast(t: String) = web.evaluateJavascript("toast(${JSONObject.quote(t)})", null)

    @Deprecated("kept for API 26")
    override fun onActivityResult(req: Int, res: Int, data: Intent?) {
        val uri = data?.data.takeIf { res == RESULT_OK }
        when (req) {
            OPEN -> { chooser?.onReceiveValue(uri?.let { arrayOf(it) }); chooser = null }
            SAVE -> {
                val b = pendingSave ?: return
                pendingSave = null
                if (uri == null) return
                runCatching { contentResolver.openOutputStream(uri)!!.use { it.write(b) } }
                    .onSuccess { toast("Arquivo salvo") }.onFailure { toast("Não foi possível salvar") }
            }
        }
    }

    // ---------- certificate: stays on this device; its password is sealed by the Android Keystore ----------
    private val fiscalDir get() = File(filesDir, "fiscal").apply { mkdirs() }
    // File names are kept from earlier versions so installed certificates keep working.
    private val pfxFile get() = File(fiscalDir, "cert.pfx")
    private val passwordFile get() = File(fiscalDir, "senha.bin")
    private var certCache: Certificate? = null
    private var sefazCache: Sefaz? = null

    private fun keystoreKey(): SecretKey {
        val ks = KeyStore.getInstance("AndroidKeyStore").apply { load(null) }
        (ks.getKey(KEY_ALIAS, null) as? SecretKey)?.let { return it }
        return KeyGenerator.getInstance(KeyProperties.KEY_ALGORITHM_AES, "AndroidKeyStore").apply {
            init(KeyGenParameterSpec.Builder(KEY_ALIAS, KeyProperties.PURPOSE_ENCRYPT or KeyProperties.PURPOSE_DECRYPT)
                .setBlockModes(KeyProperties.BLOCK_MODE_GCM).setEncryptionPaddings(KeyProperties.ENCRYPTION_PADDING_NONE).build())
        }.generateKey()
    }
    private fun seal(t: String): ByteArray {
        val c = Cipher.getInstance("AES/GCM/NoPadding").apply { init(Cipher.ENCRYPT_MODE, keystoreKey()) }
        return byteArrayOf(c.iv.size.toByte()) + c.iv + c.doFinal(t.toByteArray(Charsets.UTF_8))
    }
    private fun unseal(b: ByteArray): String {
        val n = b[0].toInt()
        val c = Cipher.getInstance("AES/GCM/NoPadding").apply { init(Cipher.DECRYPT_MODE, keystoreKey(), GCMParameterSpec(128, b, 1, n)) }
        return String(c.doFinal(b, 1 + n, b.size - 1 - n), Charsets.UTF_8)
    }

    private fun certificate(): Certificate {
        certCache?.let { return it }
        if (!pfxFile.exists() || !passwordFile.exists()) throw FiscalError("Escolha o certificado digital A1 em Ajustes › Nota fiscal.")
        val pw = runCatching { unseal(passwordFile.readBytes()) }
            .getOrElse { throw FiscalError("Não foi possível ler a senha guardada do certificado. Escolha o certificado de novo.") }
        return Certificate(pfxFile.readBytes(), pw).also { certCache = it }
    }
    private fun sefaz(): Sefaz {
        sefazCache?.let { return it }
        val roots = Sefaz.readRoots((assets.list("icp") ?: emptyArray()).map { n -> assets.open("icp/$n").use { it.readBytes() } })
        return Sefaz(certificate(), roots).also { sefazCache = it }
    }
    private fun info(c: Certificate) = JSONObject().put("holder", c.holder).put("cnpj", c.cnpj).put("validUntil", c.validUntil)

    private fun fiscal(op: String, d: JSONObject): Any? = when (op) {
        "certSave" -> {
            val bytes = Base64.decode(d.getString("pfx"), Base64.DEFAULT)
            val c = Certificate(bytes, d.getString("certPassword"))
            pfxFile.writeBytes(bytes)
            passwordFile.writeBytes(seal(c.password))
            certCache = c; sefazCache = null
            info(c)
        }
        "certInfo" -> if (pfxFile.exists()) runCatching { info(certificate()) }.getOrNull() else null
        "certDelete" -> { pfxFile.delete(); passwordFile.delete(); certCache = null; sefazCache = null; JSONObject() }
        "sign" -> Signer.sign(d.getString("xml"), d.getString("tag"), certificate()).let { JSONObject().put("xml", it.xml).put("digest", it.digest) }
        "signText" -> JSONObject().put("signature", Signer.signText(d.getString("text"), certificate()))
        "soap" -> {
            val url = d.getString("url")
            if (!url.startsWith("https://")) throw FiscalError("Endereço da SEFAZ inválido.")
            JSONObject().put("xml", sefaz().send(url, d.getString("service"), d.getString("method"), d.getString("body"), d.optInt("wait", 30000)))
        }
        "saveXml" -> {
            val name = d.getString("name")
            if (!Regex("[0-9]{4}-[0-9]{2}/[A-Za-z0-9-]+\\.xml").matches(name)) throw FiscalError("Nome de arquivo inválido.")
            // Folder name kept from earlier versions so the store finds all notes in one place.
            val f = File(File(getExternalFilesDir(null) ?: filesDir, "notas"), name)
            f.parentFile?.mkdirs(); f.writeText(d.getString("xml")); JSONObject()
        }
        "share" -> {
            val name = d.getString("name")
            if (!Regex("[A-Za-z0-9._-]+").matches(name)) throw FiscalError("Nome de arquivo inválido.")
            val dir = File(cacheDir, SharedFiles.DIR).apply { mkdirs(); listFiles()?.forEach { it.delete() } }
            File(dir, name).writeBytes(Base64.decode(d.getString("b64"), Base64.DEFAULT))
            val uri = Uri.parse("content://${SharedFiles.AUTHORITY}/$name")
            val type = d.optString("type", "application/octet-stream")
            runOnUiThread {
                val i = Intent(Intent.ACTION_SEND).setType(type).putExtra(Intent.EXTRA_STREAM, uri).putExtra(Intent.EXTRA_SUBJECT, name)
                    .addFlags(Intent.FLAG_GRANT_READ_URI_PERMISSION)
                startActivity(Intent.createChooser(i, "Enviar $name").addFlags(Intent.FLAG_GRANT_READ_URI_PERMISSION))
            }
            JSONObject()
        }
        else -> throw FiscalError("Operação desconhecida: $op")
    }

    private fun reply(id: Int, ok: Boolean, r: Any?) {
        val js = "window.__fx&&__fx($id,$ok,${r?.toString() ?: "null"})"
        web.post { web.evaluateJavascript(js, null) }
    }

    inner class Bridge {
        @JavascriptInterface fun saveFile(name: String, text: String, type: String?) = runOnUiThread {
            pendingSave = text.toByteArray(Charsets.UTF_8)
            startActivityForResult(Intent(Intent.ACTION_CREATE_DOCUMENT).addCategory(Intent.CATEGORY_OPENABLE)
                .setType(if (type.isNullOrEmpty()) "*/*" else type).putExtra(Intent.EXTRA_TITLE, name), SAVE)
        }
        @JavascriptInterface fun openUrl(url: String) = runOnUiThread { openExternal(url) }
        // WebView cannot fetch() file:// URLs, so bundled binaries are read through here.
        @JavascriptInterface fun readAsset(name: String): String? {
            if (name.contains("..")) return null
            return runCatching { Base64.encodeToString(assets.open(name).use { it.readBytes() }, Base64.NO_WRAP) }.getOrNull()
        }
        @JavascriptInterface fun autoBackup(name: String, text: String) {
            if (!Regex("natalia-backup-[0-9-]+\\.json").matches(name)) return
            runCatching {
                val dir = File(getExternalFilesDir(null) ?: filesDir, "backups").apply { mkdirs() }
                File(dir, name).writeText(text)
                dir.listFiles { f -> f.name.startsWith("natalia-backup-") }?.sortedByDescending { it.name }?.drop(KEEP_BACKUPS)?.forEach { it.delete() }
            }
        }
        @JavascriptInterface fun print() = runOnUiThread {
            (getSystemService(Context.PRINT_SERVICE) as PrintManager)
                .print("Natália Modas", web.createPrintDocumentAdapter("documento"), PrintAttributes.Builder().build())
        }
        @JavascriptInterface fun setTheme(dark: Boolean) = runOnUiThread { systemBars(dark); web.setBackgroundColor(if (dark) DARK else LIGHT) }
        @JavascriptInterface fun fiscal(id: Int, op: String, json: String) {
            worker.execute {
                try {
                    reply(id, true, fiscal(op, JSONObject(json)))
                } catch (e: Sefaz.Offline) {
                    reply(id, false, JSONObject().put("message", e.message).put("offline", true).put("maybe", e.maybe))
                } catch (e: FiscalError) {
                    reply(id, false, JSONObject().put("message", e.message))
                } catch (e: Throwable) {
                    reply(id, false, JSONObject().put("message", "Erro: ${e.message ?: e.javaClass.simpleName}"))
                }
            }
        }
    }

    companion object {
        const val SAVE = 1; const val OPEN = 2
        const val KEEP_BACKUPS = 30
        // Alias kept from earlier versions; changing it would orphan the sealed certificate password.
        const val KEY_ALIAS = "natalia-cert"
        val LIGHT = 0xFFF5F4F7.toInt(); val DARK = 0xFF121115.toInt()
    }
}

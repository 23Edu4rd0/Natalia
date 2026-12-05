package br.natalia.gestao

import android.app.Activity
import android.content.Context
import android.content.Intent
import android.net.Uri
import android.os.Bundle
import android.print.PrintAttributes
import android.print.PrintManager
import android.util.Base64
import java.io.File
import android.webkit.*

class Principal : Activity() {
    private lateinit var web: WebView
    private var escolha: ValueCallback<Array<Uri>>? = null
    private var pendenteTexto: String? = null

    override fun onCreate(estado: Bundle?) {
        super.onCreate(estado)
        window.statusBarColor = 0xFF9D3B5C.toInt()
        web = WebView(this).apply {
            settings.javaScriptEnabled = true
            settings.domStorageEnabled = true
            settings.allowFileAccess = true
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
    override fun onBackPressed() { if (web.canGoBack()) web.goBack() else super.onBackPressed() }

    private fun externo(url: String) = runCatching { startActivity(Intent(Intent.ACTION_VIEW, Uri.parse(url))) }

    private fun toast(t: String) = web.evaluateJavascript("toast('$t')", null)

    @Deprecated("API antiga, mantida por compatibilidade")
    override fun onActivityResult(req: Int, res: Int, data: Intent?) {
        val uri = data?.data.takeIf { res == RESULT_OK }
        when (req) {
            ABRIR -> { escolha?.onReceiveValue(uri?.let { arrayOf(it) }); escolha = null }
            SALVAR -> {
                val texto = pendenteTexto ?: return
                pendenteTexto = null
                if (uri == null) return
                runCatching { contentResolver.openOutputStream(uri)!!.use { it.write(texto.toByteArray()) } }
                    .onSuccess { toast("Arquivo salvo") }.onFailure { toast("Não foi possível salvar") }
            }
        }
    }

    inner class Ponte {
        @JavascriptInterface fun salvar(nome: String, texto: String, tipo: String?) = runOnUiThread {
            pendenteTexto = texto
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
                .print("Natália Modas", web.createPrintDocumentAdapter("recibo"), PrintAttributes.Builder().build())
        }
    }

    companion object { const val SALVAR = 1; const val ABRIR = 2 }
}

package br.natalia.gestao;

import android.app.Activity;
import android.content.Context;
import android.content.Intent;
import android.net.Uri;
import android.os.Bundle;
import android.print.PrintAttributes;
import android.print.PrintManager;
import android.webkit.*;
import java.io.OutputStream;
import java.nio.charset.StandardCharsets;

public class Principal extends Activity {
    WebView web;
    ValueCallback<Uri[]> escolha;
    String pendenteTexto;
    static final int SALVAR = 1, ABRIR = 2;

    @Override protected void onCreate(Bundle b) {
        super.onCreate(b);
        getWindow().setStatusBarColor(0xFF9D3B5C);
        web = new WebView(this);
        WebSettings s = web.getSettings();
        s.setJavaScriptEnabled(true);
        s.setDomStorageEnabled(true);
        s.setDatabaseEnabled(true);
        s.setAllowFileAccess(true);
        web.addJavascriptInterface(new Ponte(), "Android");
        web.setWebViewClient(new WebViewClient() {
            @Override public boolean shouldOverrideUrlLoading(WebView v, WebResourceRequest r) {
                Uri u = r.getUrl();
                if ("file".equals(u.getScheme())) return false;
                externo(u.toString()); return true;
            }
        });
        web.setWebChromeClient(new WebChromeClient() {
            @Override public boolean onShowFileChooser(WebView v, ValueCallback<Uri[]> cb, FileChooserParams p) {
                if (escolha != null) escolha.onReceiveValue(null);
                escolha = cb;
                Intent i = new Intent(Intent.ACTION_OPEN_DOCUMENT).addCategory(Intent.CATEGORY_OPENABLE).setType("*/*");
                startActivityForResult(i, ABRIR); return true;
            }
        });
        setContentView(web);
        if (b != null) web.restoreState(b); else web.loadUrl("file:///android_asset/index.html");
    }

    @Override protected void onSaveInstanceState(Bundle b) { super.onSaveInstanceState(b); web.saveState(b); }

    @Override public void onBackPressed() { if (web.canGoBack()) web.goBack(); else super.onBackPressed(); }

    void externo(String url) {
        try { startActivity(new Intent(Intent.ACTION_VIEW, Uri.parse(url))); } catch (Exception e) { }
    }

    @Override protected void onActivityResult(int req, int res, Intent data) {
        if (req == ABRIR && escolha != null) {
            escolha.onReceiveValue(res == RESULT_OK && data != null && data.getData() != null ? new Uri[]{data.getData()} : null);
            escolha = null;
        } else if (req == SALVAR && res == RESULT_OK && data != null && pendenteTexto != null) {
            try (OutputStream o = getContentResolver().openOutputStream(data.getData())) {
                o.write(pendenteTexto.getBytes(StandardCharsets.UTF_8));
                web.evaluateJavascript("toast('Arquivo salvo')", null);
            } catch (Exception e) { web.evaluateJavascript("toast('Não foi possível salvar')", null); }
            pendenteTexto = null;
        }
    }

    class Ponte {
        @JavascriptInterface public void salvar(String nome, String texto, String tipo) {
            runOnUiThread(() -> {
                pendenteTexto = texto;
                Intent i = new Intent(Intent.ACTION_CREATE_DOCUMENT).addCategory(Intent.CATEGORY_OPENABLE)
                        .setType(tipo == null || tipo.isEmpty() ? "*/*" : tipo).putExtra(Intent.EXTRA_TITLE, nome);
                startActivityForResult(i, SALVAR);
            });
        }
        @JavascriptInterface public void abrir(String url) { runOnUiThread(() -> externo(url)); }
        @JavascriptInterface public void imprimir() {
            runOnUiThread(() -> {
                PrintManager pm = (PrintManager) getSystemService(Context.PRINT_SERVICE);
                pm.print("Natália Modas", web.createPrintDocumentAdapter("recibo"), new PrintAttributes.Builder().build());
            });
        }
    }
}

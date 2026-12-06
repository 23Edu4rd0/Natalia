package br.natalia.gestao

import android.content.ContentProvider
import android.content.ContentValues
import android.database.Cursor
import android.database.MatrixCursor
import android.net.Uri
import android.os.ParcelFileDescriptor
import android.provider.OpenableColumns
import java.io.File
import java.io.FileNotFoundException

/** Entrega para outros apps (e-mail, WhatsApp, Drive) só os arquivos que o app pôs para compartilhar. */
class Arquivos : ContentProvider() {
    override fun onCreate() = true

    private fun arquivo(uri: Uri): File {
        val nome = uri.lastPathSegment ?: throw FileNotFoundException()
        if (!Regex("[A-Za-z0-9._-]+").matches(nome) || nome.startsWith(".")) throw FileNotFoundException()
        val f = File(File(context!!.cacheDir, "compartilhar"), nome)
        if (!f.isFile) throw FileNotFoundException()
        return f
    }

    override fun openFile(uri: Uri, mode: String): ParcelFileDescriptor {
        if (mode != "r") throw SecurityException("Somente leitura")
        return ParcelFileDescriptor.open(arquivo(uri), ParcelFileDescriptor.MODE_READ_ONLY)
    }

    override fun getType(uri: Uri): String = when (uri.lastPathSegment?.substringAfterLast('.')?.lowercase()) {
        "xml" -> "text/xml"; "zip" -> "application/zip"; "pdf" -> "application/pdf"; "csv" -> "text/csv"; "json" -> "application/json"
        else -> "application/octet-stream"
    }

    override fun query(uri: Uri, p: Array<String>?, s: String?, a: Array<String>?, o: String?): Cursor {
        val f = arquivo(uri)
        return MatrixCursor(arrayOf(OpenableColumns.DISPLAY_NAME, OpenableColumns.SIZE)).apply { addRow(arrayOf<Any>(f.name, f.length())) }
    }

    override fun insert(uri: Uri, v: ContentValues?): Uri? = null
    override fun delete(uri: Uri, s: String?, a: Array<String>?) = 0
    override fun update(uri: Uri, v: ContentValues?, s: String?, a: Array<String>?) = 0

    companion object { const val AUTORIDADE = "br.natalia.gestao.arquivos" }
}

package main

/*
#cgo pkg-config: gtk+-3.0
#include <gtk/gtk.h>
#include <stdlib.h>

static void nm_nome(void) {
	g_set_prgname("natalia-modas");
	g_set_application_name("Natália Modas");
}

static void nm_icone(void *janela, const unsigned char *dados, int n) {
	GdkPixbufLoader *l = gdk_pixbuf_loader_new();
	if (gdk_pixbuf_loader_write(l, dados, n, NULL) && gdk_pixbuf_loader_close(l, NULL)) {
		GdkPixbuf *p = gdk_pixbuf_loader_get_pixbuf(l);
		if (p) { gtk_window_set_icon(GTK_WINDOW(janela), p); gtk_window_set_default_icon(p); }
	} else {
		gdk_pixbuf_loader_close(l, NULL);
	}
	g_object_unref(l);
}

static void nm_frente(void *janela) { gtk_window_present(GTK_WINDOW(janela)); }

static void nm_tema(int escuro) {
	GtkSettings *s = gtk_settings_get_default();
	if (s) g_object_set(s, "gtk-application-prefer-dark-theme", escuro ? TRUE : FALSE, NULL);
}

static char *nm_salvar(void *janela, const char *pasta, const char *nome) {
	GtkFileChooserNative *d = gtk_file_chooser_native_new("Salvar", GTK_WINDOW(janela),
		GTK_FILE_CHOOSER_ACTION_SAVE, "_Salvar", "_Cancelar");
	GtkFileChooser *fc = GTK_FILE_CHOOSER(d);
	gtk_file_chooser_set_do_overwrite_confirmation(fc, TRUE);
	gtk_file_chooser_set_current_folder(fc, pasta);
	gtk_file_chooser_set_current_name(fc, nome);
	char *r = NULL;
	if (gtk_native_dialog_run(GTK_NATIVE_DIALOG(d)) == GTK_RESPONSE_ACCEPT) r = gtk_file_chooser_get_filename(fc);
	g_object_unref(d);
	return r;
}

static void nm_aviso(const char *msg) {
	if (!gtk_init_check(NULL, NULL)) return;
	GtkWidget *d = gtk_message_dialog_new(NULL, 0, GTK_MESSAGE_ERROR, GTK_BUTTONS_OK, "%s", msg);
	gtk_window_set_title(GTK_WINDOW(d), "Natália Modas");
	gtk_dialog_run(GTK_DIALOG(d));
	gtk_widget_destroy(d);
}

static const char *nm_documentos(void) { return g_get_user_special_dir(G_USER_DIRECTORY_DOCUMENTS); }
*/
import "C"

import (
	"errors"
	"fmt"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"unsafe"

	"natalia/pc/webview"
)

func prepararSistema() {
	// evita janela em branco com algumas placas de vídeo (NVIDIA) e no Wayland
	if os.Getenv("WEBKIT_DISABLE_DMABUF_RENDERER") == "" {
		os.Setenv("WEBKIT_DISABLE_DMABUF_RENDERER", "1")
	}
	C.nm_nome()
}

func prepararJanela(w webview.WebView) {
	if b, err := embutido.ReadFile("embutido/icone.png"); err == nil && len(b) > 0 {
		C.nm_icone(w.Window(), (*C.uchar)(unsafe.Pointer(&b[0])), C.int(len(b)))
	}
}

func trazerParaFrente(w webview.WebView) { C.nm_frente(w.Window()) }

func temaEscuro(_ webview.WebView, escuro bool) {
	v := 0
	if escuro {
		v = 1
	}
	C.nm_tema(C.int(v))
}

func escolherOndeSalvar(nome string) string {
	var r string
	naJanela(func() {
		p, n := C.CString(documentos()), C.CString(nome)
		defer C.free(unsafe.Pointer(p))
		defer C.free(unsafe.Pointer(n))
		if f := C.nm_salvar(janela.Window(), p, n); f != nil {
			r = C.GoString(f)
			C.g_free(C.gpointer(f))
		}
	})
	return r
}

func aviso(msg string) {
	fmt.Fprintln(os.Stderr, msg)
	m := C.CString(msg)
	defer C.free(unsafe.Pointer(m))
	C.nm_aviso(m)
}

func semNavegador() {
	aviso("Não foi possível abrir a janela do programa. Confira se a biblioteca WebKitGTK está instalada " +
		"(no Ubuntu, Mint e Debian: sudo apt install libwebkit2gtk-4.1-0).")
}

func pastaDocumentos() string {
	if d := C.nm_documentos(); d != nil {
		return C.GoString(d)
	}
	h, _ := os.UserHomeDir()
	return filepath.Join(h, "Documents")
}

func rodarSolto(nome string, args ...string) error {
	c := exec.Command(nome, args...)
	if err := c.Start(); err != nil {
		return err
	}
	go c.Wait()
	return nil
}

func abrirExterno(u string) { rodarSolto("xdg-open", u) }

func mostrarNaPasta(f string) {
	// abre o gerenciador de arquivos já com o arquivo selecionado; se não der, abre a pasta
	uri := (&url.URL{Scheme: "file", Path: f}).String()
	c := exec.Command("gdbus", "call", "--session", "--dest", "org.freedesktop.FileManager1",
		"--object-path", "/org/freedesktop/FileManager1", "--method", "org.freedesktop.FileManager1.ShowItems",
		"['"+uri+"']", "")
	go func() {
		if c.Run() != nil {
			rodarSolto("xdg-open", filepath.Dir(f))
		}
	}()
}

func cifrar(t string) ([]byte, error) { return cifrarLocal(t) }

func decifrarSistema([]byte) (string, error) { return "", errors.New("não disponível no Linux") }

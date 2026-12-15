package main

/*
#cgo pkg-config: gtk+-3.0
#include <gtk/gtk.h>
#include <stdlib.h>

static void nm_set_name(void) {
	g_set_prgname("natalia-modas");
	g_set_application_name("Natália Modas");
}

static void nm_set_icon(void *win, const unsigned char *data, int n) {
	GdkPixbufLoader *l = gdk_pixbuf_loader_new();
	if (gdk_pixbuf_loader_write(l, data, n, NULL) && gdk_pixbuf_loader_close(l, NULL)) {
		GdkPixbuf *p = gdk_pixbuf_loader_get_pixbuf(l);
		if (p) { gtk_window_set_icon(GTK_WINDOW(win), p); gtk_window_set_default_icon(p); }
	} else {
		gdk_pixbuf_loader_close(l, NULL);
	}
	g_object_unref(l);
}

static void nm_present(void *win) { gtk_window_present(GTK_WINDOW(win)); }

static void nm_dark_theme(int dark) {
	GtkSettings *s = gtk_settings_get_default();
	if (s) g_object_set(s, "gtk-application-prefer-dark-theme", dark ? TRUE : FALSE, NULL);
}

static char *nm_save_dialog(void *win, const char *folder, const char *name) {
	GtkFileChooserNative *d = gtk_file_chooser_native_new("Salvar", GTK_WINDOW(win),
		GTK_FILE_CHOOSER_ACTION_SAVE, "_Salvar", "_Cancelar");
	GtkFileChooser *fc = GTK_FILE_CHOOSER(d);
	gtk_file_chooser_set_do_overwrite_confirmation(fc, TRUE);
	gtk_file_chooser_set_current_folder(fc, folder);
	gtk_file_chooser_set_current_name(fc, name);
	char *r = NULL;
	if (gtk_native_dialog_run(GTK_NATIVE_DIALOG(d)) == GTK_RESPONSE_ACCEPT) r = gtk_file_chooser_get_filename(fc);
	g_object_unref(d);
	return r;
}

static void nm_alert(const char *msg) {
	if (!gtk_init_check(NULL, NULL)) return;
	GtkWidget *d = gtk_message_dialog_new(NULL, 0, GTK_MESSAGE_ERROR, GTK_BUTTONS_OK, "%s", msg);
	gtk_window_set_title(GTK_WINDOW(d), "Natália Modas");
	gtk_dialog_run(GTK_DIALOG(d));
	gtk_widget_destroy(d);
}

static const char *nm_documents(void) { return g_get_user_special_dir(G_USER_DIRECTORY_DOCUMENTS); }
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

	"natalia/desktop/webview"
)

func setupSystem() {
	// Avoids a blank window with some NVIDIA drivers and on Wayland.
	if os.Getenv("WEBKIT_DISABLE_DMABUF_RENDERER") == "" {
		os.Setenv("WEBKIT_DISABLE_DMABUF_RENDERER", "1")
	}
	C.nm_set_name()
}

func setupWindow(w webview.WebView) {
	if b, err := bundle.ReadFile("bundle/icon.png"); err == nil && len(b) > 0 {
		C.nm_set_icon(w.Window(), (*C.uchar)(unsafe.Pointer(&b[0])), C.int(len(b)))
	}
}

func bringToFront(w webview.WebView) { C.nm_present(w.Window()) }

func setDarkTheme(_ webview.WebView, dark bool) {
	v := 0
	if dark {
		v = 1
	}
	C.nm_dark_theme(C.int(v))
}

func chooseSavePath(name string) string {
	var r string
	onWindow(func() {
		p, n := C.CString(documents()), C.CString(name)
		defer C.free(unsafe.Pointer(p))
		defer C.free(unsafe.Pointer(n))
		if f := C.nm_save_dialog(window.Window(), p, n); f != nil {
			r = C.GoString(f)
			C.g_free(C.gpointer(f))
		}
	})
	return r
}

func alert(msg string) {
	fmt.Fprintln(os.Stderr, msg)
	m := C.CString(msg)
	defer C.free(unsafe.Pointer(m))
	C.nm_alert(m)
}

func noWebview() {
	alert("Não foi possível abrir a janela do programa. Confira se a biblioteca WebKitGTK está instalada " +
		"(no Ubuntu, Mint e Debian: sudo apt install libwebkit2gtk-4.1-0).")
}

func documentsDir() string {
	if d := C.nm_documents(); d != nil {
		return C.GoString(d)
	}
	h, _ := os.UserHomeDir()
	return filepath.Join(h, "Documents")
}

func startDetached(name string, args ...string) error {
	c := exec.Command(name, args...)
	if err := c.Start(); err != nil {
		return err
	}
	go c.Wait()
	return nil
}

func openExternal(u string) { startDetached("xdg-open", u) }

func showInFolder(f string) {
	// Not every file manager implements FileManager1, so fall back to opening the folder.
	uri := (&url.URL{Scheme: "file", Path: f}).String()
	c := exec.Command("gdbus", "call", "--session", "--dest", "org.freedesktop.FileManager1",
		"--object-path", "/org/freedesktop/FileManager1", "--method", "org.freedesktop.FileManager1.ShowItems",
		"['"+uri+"']", "")
	go func() {
		if c.Run() != nil {
			startDetached("xdg-open", filepath.Dir(f))
		}
	}()
}

func seal(t string) ([]byte, error) { return sealLocal(t) }

func unsealSystem([]byte) (string, error) { return "", errors.New("not available on Linux") }

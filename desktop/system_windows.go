package main

import (
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"syscall"
	"unsafe"

	"natalia/desktop/webview"
)

var (
	user32   = syscall.NewLazyDLL("user32.dll")
	shell32  = syscall.NewLazyDLL("shell32.dll")
	comdlg32 = syscall.NewLazyDLL("comdlg32.dll")
	crypt32  = syscall.NewLazyDLL("crypt32.dll")
	kernel32 = syscall.NewLazyDLL("kernel32.dll")
	dwmapi   = syscall.NewLazyDLL("dwmapi.dll")

	pMessageBox      = user32.NewProc("MessageBoxW")
	pShowWindow      = user32.NewProc("ShowWindow")
	pIsIconic        = user32.NewProc("IsIconic")
	pSetForeground   = user32.NewProc("SetForegroundWindow")
	pShellExecute    = shell32.NewProc("ShellExecuteW")
	pSHGetFolderPath = shell32.NewProc("SHGetFolderPathW")
	pGetSaveFileName = comdlg32.NewProc("GetSaveFileNameW")
	pProtect         = crypt32.NewProc("CryptProtectData")
	pUnprotect       = crypt32.NewProc("CryptUnprotectData")
	pLocalFree       = kernel32.NewProc("LocalFree")
	pDwmSetAttr      = dwmapi.NewProc("DwmSetWindowAttribute")
)

func u16(s string) *uint16 { p, _ := syscall.UTF16PtrFromString(s); return p }

func setupSystem() {}

// The window icon comes from the .exe resource 32512.
func setupWindow(w webview.WebView) {}

func bringToFront(w webview.WebView) {
	h := uintptr(w.Window())
	if r, _, _ := pIsIconic.Call(h); r != 0 {
		pShowWindow.Call(h, 9) // SW_RESTORE
	}
	pSetForeground.Call(h)
}

// DWMWA_USE_IMMERSIVE_DARK_MODE (20) exists only on Windows 10 20H1+ and 11.
func setDarkTheme(w webview.WebView, dark bool) {
	if pDwmSetAttr.Find() != nil {
		return
	}
	v := int32(0)
	if dark {
		v = 1
	}
	pDwmSetAttr.Call(uintptr(w.Window()), 20, uintptr(unsafe.Pointer(&v)), 4)
}

type openFileName struct {
	lStructSize       uint32
	hwndOwner         uintptr
	hInstance         uintptr
	lpstrFilter       *uint16
	lpstrCustomFilter *uint16
	nMaxCustFilter    uint32
	nFilterIndex      uint32
	lpstrFile         *uint16
	nMaxFile          uint32
	lpstrFileTitle    *uint16
	nMaxFileTitle     uint32
	lpstrInitialDir   *uint16
	lpstrTitle        *uint16
	flags             uint32
	nFileOffset       uint16
	nFileExtension    uint16
	lpstrDefExt       *uint16
	lCustData         uintptr
	lpfnHook          uintptr
	lpTemplateName    *uint16
	pvReserved        uintptr
	dwReserved        uint32
	flagsEx           uint32
}

func chooseSavePath(name string) string {
	var r string
	onWindow(func() {
		buf := make([]uint16, 4096)
		n, _ := syscall.UTF16FromString(name)
		copy(buf, n)
		ext := filepath.Ext(name)
		var filter []uint16
		if ext != "" {
			f, _ := syscall.UTF16FromString("Arquivo " + ext + "\x00*" + ext + "\x00Todos os arquivos\x00*.*\x00")
			filter = f
		}
		o := openFileName{
			hwndOwner:       uintptr(window.Window()),
			lpstrFile:       &buf[0],
			nMaxFile:        uint32(len(buf)),
			lpstrInitialDir: u16(documents()),
			lpstrTitle:      u16("Salvar"),
			flags:           0x2 | 0x8 | 0x800 | 0x80000, // OVERWRITEPROMPT | NOCHANGEDIR | PATHMUSTEXIST | EXPLORER
		}
		if len(filter) > 0 {
			o.lpstrFilter = &filter[0]
			o.lpstrDefExt = u16(ext[1:])
		}
		o.lStructSize = uint32(unsafe.Sizeof(o))
		if ok, _, _ := pGetSaveFileName.Call(uintptr(unsafe.Pointer(&o))); ok != 0 {
			r = syscall.UTF16ToString(buf)
		}
	})
	return r
}

func alert(msg string) {
	pMessageBox.Call(0, uintptr(unsafe.Pointer(u16(msg))), uintptr(unsafe.Pointer(u16(title))), 0x10)
}

func noWebview() {
	alert("Para abrir o programa, o Windows precisa do Microsoft Edge WebView2 (gratuito, da Microsoft). " +
		"Ao clicar em OK, a página de download será aberta: instale e abra o programa de novo.")
	openExternal("https://go.microsoft.com/fwlink/p/?LinkId=2124703")
}

func documentsDir() string {
	buf := make([]uint16, 520)
	if r, _, _ := pSHGetFolderPath.Call(0, 5, 0, 0, uintptr(unsafe.Pointer(&buf[0]))); r == 0 { // CSIDL_PERSONAL
		return syscall.UTF16ToString(buf)
	}
	h, _ := os.UserHomeDir()
	return filepath.Join(h, "Documents")
}

func openExternal(u string) {
	pShellExecute.Call(0, uintptr(unsafe.Pointer(u16("open"))), uintptr(unsafe.Pointer(u16(u))), 0, 0, 1)
}

func showInFolder(f string) {
	c := exec.Command("explorer.exe")
	c.SysProcAttr = &syscall.SysProcAttr{CmdLine: `explorer.exe /select,"` + f + `"`}
	if c.Start() == nil {
		go c.Wait()
	}
}

// ---------- certificate password: Windows DPAPI ----------

type blob struct {
	n uint32
	p *byte
}

func dpapi(proc *syscall.LazyProc, data []byte) ([]byte, error) {
	if len(data) == 0 {
		data = []byte{0}
	}
	in := blob{uint32(len(data)), &data[0]}
	var out blob
	r, _, e := proc.Call(uintptr(unsafe.Pointer(&in)), 0, 0, 0, 0, 1, uintptr(unsafe.Pointer(&out))) // UI_FORBIDDEN
	if r == 0 {
		return nil, e
	}
	defer pLocalFree.Call(uintptr(unsafe.Pointer(out.p)))
	return append([]byte{}, unsafe.Slice(out.p, out.n)...), nil
}

func seal(t string) ([]byte, error) {
	b, err := dpapi(pProtect, append([]byte(t), 0)) // trailing NUL so an empty password is still a non-empty blob
	if err != nil {
		return sealLocal(t)
	}
	return append([]byte{formatSystem}, b...), nil
}

func unsealSystem(b []byte) (string, error) {
	p, err := dpapi(pUnprotect, b)
	if err != nil {
		return "", err
	}
	if len(p) == 0 || p[len(p)-1] != 0 {
		return "", errors.New("corrupted password")
	}
	return string(p[:len(p)-1]), nil
}

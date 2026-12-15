package main

import (
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"syscall"
	"unsafe"

	"natalia/pc/webview"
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

func prepararSistema() {}

// o ícone da janela vem do próprio .exe (recurso 32512)
func prepararJanela(w webview.WebView) {}

func trazerParaFrente(w webview.WebView) {
	h := uintptr(w.Window())
	if r, _, _ := pIsIconic.Call(h); r != 0 {
		pShowWindow.Call(h, 9) // SW_RESTORE
	}
	pSetForeground.Call(h)
}

// barra de título escura junto com o tema escuro do app (Windows 10 20H1+ e Windows 11)
func temaEscuro(w webview.WebView, escuro bool) {
	if pDwmSetAttr.Find() != nil {
		return
	}
	v := int32(0)
	if escuro {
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

func escolherOndeSalvar(nome string) string {
	var r string
	naJanela(func() {
		buf := make([]uint16, 4096)
		n, _ := syscall.UTF16FromString(nome)
		copy(buf, n)
		ext := filepath.Ext(nome)
		var filtro []uint16
		if ext != "" {
			f, _ := syscall.UTF16FromString("Arquivo " + ext + "\x00*" + ext + "\x00Todos os arquivos\x00*.*\x00")
			filtro = f
		}
		o := openFileName{
			hwndOwner:       uintptr(janela.Window()),
			lpstrFile:       &buf[0],
			nMaxFile:        uint32(len(buf)),
			lpstrInitialDir: u16(documentos()),
			lpstrTitle:      u16("Salvar"),
			flags:           0x2 | 0x8 | 0x800 | 0x80000, // OVERWRITEPROMPT | NOCHANGEDIR | PATHMUSTEXIST | EXPLORER
		}
		if len(filtro) > 0 {
			o.lpstrFilter = &filtro[0]
			o.lpstrDefExt = u16(ext[1:])
		}
		o.lStructSize = uint32(unsafe.Sizeof(o))
		if ok, _, _ := pGetSaveFileName.Call(uintptr(unsafe.Pointer(&o))); ok != 0 {
			r = syscall.UTF16ToString(buf)
		}
	})
	return r
}

func aviso(msg string) {
	pMessageBox.Call(0, uintptr(unsafe.Pointer(u16(msg))), uintptr(unsafe.Pointer(u16(titulo))), 0x10)
}

func semNavegador() {
	aviso("Para abrir o programa, o Windows precisa do Microsoft Edge WebView2 (gratuito, da Microsoft). " +
		"Ao clicar em OK, a página de download será aberta: instale e abra o programa de novo.")
	abrirExterno("https://go.microsoft.com/fwlink/p/?LinkId=2124703")
}

func pastaDocumentos() string {
	buf := make([]uint16, 520)
	if r, _, _ := pSHGetFolderPath.Call(0, 5, 0, 0, uintptr(unsafe.Pointer(&buf[0]))); r == 0 { // CSIDL_PERSONAL
		return syscall.UTF16ToString(buf)
	}
	h, _ := os.UserHomeDir()
	return filepath.Join(h, "Documents")
}

func abrirExterno(u string) {
	pShellExecute.Call(0, uintptr(unsafe.Pointer(u16("open"))), uintptr(unsafe.Pointer(u16(u))), 0, 0, 1)
}

func mostrarNaPasta(f string) {
	c := exec.Command("explorer.exe")
	c.SysProcAttr = &syscall.SysProcAttr{CmdLine: `explorer.exe /select,"` + f + `"`}
	if c.Start() == nil {
		go c.Wait()
	}
}

// ---------- senha do certificado: proteção de dados do Windows (DPAPI) ----------

type blob struct {
	n uint32
	p *byte
}

func dpapi(proc *syscall.LazyProc, dados []byte) ([]byte, error) {
	if len(dados) == 0 {
		dados = []byte{0}
	}
	in := blob{uint32(len(dados)), &dados[0]}
	var out blob
	r, _, e := proc.Call(uintptr(unsafe.Pointer(&in)), 0, 0, 0, 0, 1, uintptr(unsafe.Pointer(&out))) // UI_FORBIDDEN
	if r == 0 {
		return nil, e
	}
	defer pLocalFree.Call(uintptr(unsafe.Pointer(out.p)))
	return append([]byte{}, unsafe.Slice(out.p, out.n)...), nil
}

func cifrar(t string) ([]byte, error) {
	b, err := dpapi(pProtect, append([]byte(t), 0)) // o 0 no fim permite guardar senha vazia
	if err != nil {
		return cifrarLocal(t)
	}
	return append([]byte{3}, b...), nil
}

func decifrarSistema(b []byte) (string, error) {
	p, err := dpapi(pUnprotect, b)
	if err != nil {
		return "", err
	}
	if len(p) == 0 || p[len(p)-1] != 0 {
		return "", errors.New("senha danificada")
	}
	return string(p[:len(p)-1]), nil
}

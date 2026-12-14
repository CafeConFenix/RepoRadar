package main

import (
	"os"
	"syscall"
	"unsafe"
)

var (
	shell32  = syscall.NewLazyDLL("shell32.dll")
	user32   = syscall.NewLazyDLL("user32.dll")
	crypt32  = syscall.NewLazyDLL("crypt32.dll")
	kernel32 = syscall.NewLazyDLL("kernel32.dll")
)

func utf(s string) *uint16 { p, _ := syscall.UTF16PtrFromString(s); return p }

// openBrowser abre la dirección en el navegador predeterminado de Windows.
func openBrowser(url string) {
	r, _, _ := shell32.NewProc("ShellExecuteW").Call(0, uintptr(unsafe.Pointer(utf("open"))), uintptr(unsafe.Pointer(utf(url))), 0, 0, 1)
	if r <= 32 {
		fatal("No se pudo abrir el navegador. Elige un navegador predeterminado en Configuración de Windows.")
	}
}

func fatal(msg string) {
	user32.NewProc("MessageBoxW").Call(0, uintptr(unsafe.Pointer(utf(msg))), uintptr(unsafe.Pointer(utf("RepoRadar"))), 0x10)
	os.Exit(1)
}

type blob struct {
	n    uint32
	data *byte
}

// dpapi cifra o descifra con la cuenta de Windows del usuario.
func dpapi(proc string, in []byte) ([]byte, error) {
	if len(in) == 0 {
		return nil, syscall.EINVAL
	}
	src := blob{uint32(len(in)), &in[0]}
	var dst blob
	r, _, err := crypt32.NewProc(proc).Call(uintptr(unsafe.Pointer(&src)), 0, 0, 0, 0, 1, uintptr(unsafe.Pointer(&dst)))
	if r == 0 {
		return nil, err
	}
	defer kernel32.NewProc("LocalFree").Call(uintptr(unsafe.Pointer(dst.data)))
	return append([]byte(nil), unsafe.Slice(dst.data, dst.n)...), nil
}

func saveToken(path, token string) error {
	enc, err := dpapi("CryptProtectData", []byte(token))
	if err != nil {
		return err
	}
	return os.WriteFile(path, enc, 0o600)
}

func loadToken(path string) string {
	enc, err := os.ReadFile(path)
	if err != nil {
		return ""
	}
	dec, err := dpapi("CryptUnprotectData", enc)
	if err != nil {
		return ""
	}
	return string(dec)
}

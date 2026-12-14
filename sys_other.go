//go:build !windows

package main

import (
	"fmt"
	"os"
	"os/exec"
)

func openBrowser(url string) {
	fmt.Println("Abre:", url)
	exec.Command("xdg-open", url).Start()
}

func fatal(msg string) {
	fmt.Fprintln(os.Stderr, msg)
	os.Exit(1)
}

func saveToken(path, token string) error { return os.WriteFile(path, []byte(token), 0o600) }

func loadToken(path string) string {
	b, _ := os.ReadFile(path)
	return string(b)
}

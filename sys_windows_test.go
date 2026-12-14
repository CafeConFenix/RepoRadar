package main

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestTokenIsStoredEncrypted(t *testing.T) {
	p := filepath.Join(t.TempDir(), "s.bin")
	if err := saveToken(p, "secreto-123"); err != nil {
		t.Fatal(err)
	}
	raw, _ := os.ReadFile(p)
	if strings.Contains(string(raw), "secreto-123") {
		t.Fatal("token stored in clear text")
	}
	if got := loadToken(p); got != "secreto-123" {
		t.Fatalf("got %q", got)
	}
}

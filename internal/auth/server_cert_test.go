package auth

import (
	"bytes"
	"crypto/x509"
	"os"
	"path/filepath"
	"testing"
)

func TestServerCertificate(t *testing.T) {
	if _, err := os.Stat("../../config.toml"); os.IsNotExist(err) {
		t.Skip("local config.toml required")
	}
	base, err := os.MkdirTemp("../../config", "cert-")
	if err != nil {
		t.Fatal(err)
	}
	defer os.RemoveAll(base)
	dir := filepath.Join(base, "server")
	first, err := LoadServerCertificate(dir)
	if err != nil {
		t.Fatal(err)
	}
	cert, err := x509.ParseCertificate(first.Certificate[0])
	if err != nil {
		t.Fatal(err)
	}
	if cert.PublicKeyAlgorithm != x509.Ed25519 {
		t.Fatal("expected Ed25519")
	}
	if err := cert.CheckSignature(cert.SignatureAlgorithm, cert.RawTBSCertificate, cert.Signature); err != nil {
		t.Fatal(err)
	}
	key, err := os.Stat(filepath.Join(dir, "server.key"))
	if err != nil {
		t.Fatal(err)
	}
	if key.Mode().Perm()&0077 != 0 {
		t.Fatal("private key accessible to other users")
	}
	second, err := LoadServerCertificate(dir)
	if err != nil || !bytes.Equal(first.Certificate[0], second.Certificate[0]) {
		t.Fatalf("certificate not reused: %v", err)
	}
	if err := os.Remove(filepath.Join(dir, "server.key")); err != nil {
		t.Fatal(err)
	}
	if _, err := LoadServerCertificate(dir); err == nil {
		t.Fatal("expected missing key error")
	}
}

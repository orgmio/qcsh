package auth

import (
	"bytes"
	"crypto/ed25519"
	"crypto/tls"
	"crypto/x509"
	"encoding/pem"
	"os"
	"path/filepath"
	"testing"
	"time"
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
	if want := cert.NotBefore.Add(5*time.Minute).AddDate(100, 0, 0); !cert.NotAfter.Equal(want) {
		t.Fatalf("certificate expires at %v, want %v", cert.NotAfter, want)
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
	// 模拟旧证书分别在启动前和运行期间过期。
	path := filepath.Join(dir, "server.crt")
	expired, err := signCertificate(first.PrivateKey.(ed25519.PrivateKey), time.Now().UTC().AddDate(-101, 0, 0))
	if err != nil {
		t.Fatal(err)
	}
	for _, running := range []bool{false, true} {
		if err := os.WriteFile(path, pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: expired}), 0644); err != nil {
			t.Fatal(err)
		}
		var renewed *tls.Certificate
		if running {
			old, err := tls.LoadX509KeyPair(path, filepath.Join(dir, "server.key"))
			if err != nil {
				t.Fatal(err)
			}
			old.Leaf, err = x509.ParseCertificate(expired)
			if err != nil {
				t.Fatal(err)
			}
			get := ServerCertificateGetter(dir, old)
			renewed, err = get(nil)
			if err != nil {
				t.Fatal(err)
			}
		} else {
			next, err := LoadServerCertificate(dir)
			if err != nil {
				t.Fatal(err)
			}
			renewed = &next
		}
		if !renewed.Leaf.NotAfter.After(time.Now().AddDate(99, 0, 0)) || !bytes.Equal(renewed.Leaf.RawSubjectPublicKeyInfo, cert.RawSubjectPublicKeyInfo) {
			t.Fatal("invalid renewal or changed host key")
		}
		saved, err := tls.LoadX509KeyPair(path, filepath.Join(dir, "server.key"))
		if err != nil || !bytes.Equal(saved.Certificate[0], renewed.Certificate[0]) {
			t.Fatalf("renewal not persisted: %v", err)
		}
	}
	if err := os.Remove(filepath.Join(dir, "server.key")); err != nil {
		t.Fatal(err)
	}
	if _, err := LoadServerCertificate(dir); err == nil {
		t.Fatal("expected missing key error")
	}
}

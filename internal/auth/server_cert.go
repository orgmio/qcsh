package auth

import (
	"bytes"
	"crypto/ed25519"
	"crypto/rand"
	"crypto/tls"
	"crypto/x509"
	"crypto/x509/pkix"
	"encoding/pem"
	"fmt"
	"os"
	"path/filepath"
	"sync"
	"time"
)

func LoadServerCertificate(dir string) (tls.Certificate, error) {
	certPath := filepath.Join(dir, "server.crt")
	keyPath := filepath.Join(dir, "server.key")

	// 只有两个文件都不存在时才生成，避免意外更换服务器身份。
	_, certErr := os.Lstat(certPath)
	_, keyErr := os.Lstat(keyPath)
	if os.IsNotExist(certErr) && os.IsNotExist(keyErr) {
		if err := os.MkdirAll(dir, 0700); err != nil {
			return tls.Certificate{}, err
		}
		if err := generateCertificate(certPath, keyPath); err != nil {
			return tls.Certificate{}, err
		}
	}
	return loadOrRenew(dir, time.Now().UTC())
}

// 握手时检查缓存，到期后串行续签，已建立的连接继续使用原证书。
func ServerCertificateGetter(dir string, initial tls.Certificate) func(*tls.ClientHelloInfo) (*tls.Certificate, error) {
	var mu sync.Mutex
	current := &initial
	return func(*tls.ClientHelloInfo) (*tls.Certificate, error) {
		mu.Lock()
		defer mu.Unlock()
		now := time.Now().UTC()
		if !now.Before(current.Leaf.NotAfter) {
			next, err := loadOrRenew(dir, now)
			if err != nil {
				return nil, err
			}
			current = &next
		}
		return current, nil
	}
}

func loadOrRenew(dir string, now time.Time) (tls.Certificate, error) {
	path := filepath.Join(dir, "server.crt")
	keyPath := filepath.Join(dir, "server.key")
	pair, err := tls.LoadX509KeyPair(path, keyPath)
	if err != nil {
		return tls.Certificate{}, err
	}
	pair.Leaf, err = x509.ParseCertificate(pair.Certificate[0])
	if err != nil {
		return tls.Certificate{}, err
	}
	leaf := pair.Leaf
	if now.Before(leaf.NotAfter) {
		return pair, nil
	}
	// 仅续签程序生成的自签证书，避免覆盖外部证书链。
	key, ok := pair.PrivateKey.(ed25519.PrivateKey)
	if !ok || len(pair.Certificate) != 1 || leaf.Subject.CommonName != "QUICShell" || !bytes.Equal(leaf.RawIssuer, leaf.RawSubject) || leaf.CheckSignature(leaf.SignatureAlgorithm, leaf.RawTBSCertificate, leaf.Signature) != nil {
		return tls.Certificate{}, fmt.Errorf("expired server certificate requires manual replacement")
	}
	info, err := os.Lstat(path)
	if err != nil {
		return tls.Certificate{}, err
	}
	if !info.Mode().IsRegular() {
		return tls.Certificate{}, fmt.Errorf("cannot renew non-regular server certificate")
	}
	der, err := signCertificate(key, now)
	if err != nil {
		return tls.Certificate{}, err
	}
	pair.Leaf, err = x509.ParseCertificate(der)
	if err != nil {
		return tls.Certificate{}, err
	}
	pair.Certificate[0] = der
	// 同目录原子替换，写入失败时保留原文件。
	tmp, err := os.CreateTemp(dir, ".server.crt-*")
	if err != nil {
		return tls.Certificate{}, err
	}
	defer os.Remove(tmp.Name())
	err = pem.Encode(tmp, &pem.Block{Type: "CERTIFICATE", Bytes: der})
	if closeErr := tmp.Close(); err == nil {
		err = closeErr
	}
	if err != nil {
		return tls.Certificate{}, err
	}
	if err = os.Chmod(tmp.Name(), info.Mode().Perm()); err != nil {
		return tls.Certificate{}, err
	}
	if err = os.Rename(tmp.Name(), path); err != nil {
		return tls.Certificate{}, err
	}
	return pair, nil
}

func generateCertificate(certPath, keyPath string) error {
	_, privateKey, err := ed25519.GenerateKey(rand.Reader)
	if err != nil {
		return err
	}

	cert, err := signCertificate(privateKey, time.Now().UTC())
	if err != nil {
		return err
	}
	key, err := x509.MarshalPKCS8PrivateKey(privateKey)
	if err != nil {
		return err
	}

	if err := writePEM(keyPath, "PRIVATE KEY", key, 0600); err != nil {
		return err
	}
	return writePEM(certPath, "CERTIFICATE", cert, 0644)
}

func writePEM(path, kind string, data []byte, mode os.FileMode) error {
	file, err := os.OpenFile(path, os.O_WRONLY|os.O_CREATE|os.O_EXCL, mode)
	if err != nil {
		return err
	}
	if err := pem.Encode(file, &pem.Block{Type: kind, Bytes: data}); err != nil {
		file.Close()
		return fmt.Errorf("write %s: %w", path, err)
	}
	return file.Close()
}

func signCertificate(key ed25519.PrivateKey, now time.Time) ([]byte, error) {
	template := &x509.Certificate{
		Subject:     pkix.Name{CommonName: "QUICShell"},
		NotBefore:   now.Add(-5 * time.Minute),
		NotAfter:    now.AddDate(100, 0, 0),
		KeyUsage:    x509.KeyUsageDigitalSignature,
		ExtKeyUsage: []x509.ExtKeyUsage{x509.ExtKeyUsageServerAuth},
	}

	// 证书和签发者使用同一个模板，即自签。
	return x509.CreateCertificate(rand.Reader, template, template, key.Public(), key)
}

package auth

import (
	"crypto/ed25519"
	"crypto/rand"
	"crypto/tls"
	"crypto/x509"
	"encoding/base64"
	"encoding/pem"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"time"
)

const IdentityName = "id_ed25519.key"

func publicLine(pub ed25519.PublicKey) string {
	return "qcsh-ed25519 " + base64.StdEncoding.EncodeToString(pub)
}

func GenerateIdentity(path string) error {
	if err := os.MkdirAll(filepath.Dir(path), 0700); err != nil {
		return err
	}
	pub, priv, err := ed25519.GenerateKey(rand.Reader)
	if err != nil {
		return err
	}
	defer clear(priv)
	der, err := x509.MarshalPKCS8PrivateKey(priv)
	if err != nil {
		return err
	}
	defer clear(der)
	// 两个文件均独占创建，不替换已有密钥。
	file, err := os.OpenFile(path+".pub", os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0644)
	if err != nil {
		return err
	}
	_, err = fmt.Fprintln(file, publicLine(pub))
	err = errors.Join(err, file.Close())
	if err == nil {
		err = writePEM(path, "PRIVATE KEY", der, 0600)
	}
	if err != nil {
		os.Remove(path + ".pub")
	}
	return err
}

// 将长期身份密钥装入临时客户端证书，TLS 握手负责证明私钥持有权。
func loadIdentity(path string) (*tls.Certificate, error) {
	info, err := os.Lstat(path)
	if err != nil {
		return nil, err
	}
	if !info.Mode().IsRegular() || (runtime.GOOS != "windows" && info.Mode().Perm()&0077 != 0) {
		return nil, fmt.Errorf("expected a private key file with mode 0600: %s", path)
	}
	raw, err := os.ReadFile(path)
	if err != nil {
		return nil, err
	}
	defer clear(raw)
	block, rest := pem.Decode(raw)
	if block == nil || block.Type != "PRIVATE KEY" || len(rest) != 0 {
		return nil, errors.New("invalid QCSH private key")
	}
	defer clear(block.Bytes)
	key, err := x509.ParsePKCS8PrivateKey(block.Bytes)
	if err != nil {
		return nil, err
	}
	priv, ok := key.(ed25519.PrivateKey)
	if !ok {
		return nil, errors.New("expected an Ed25519 private key")
	}
	now := time.Now()
	cert := &x509.Certificate{NotBefore: now.Add(-time.Minute), NotAfter: now.Add(time.Hour), KeyUsage: x509.KeyUsageDigitalSignature, ExtKeyUsage: []x509.ExtKeyUsage{x509.ExtKeyUsageClientAuth}}
	der, err := x509.CreateCertificate(rand.Reader, cert, cert, priv.Public(), priv)
	if err != nil {
		return nil, err
	}
	return &tls.Certificate{Certificate: [][]byte{der}, PrivateKey: priv}, nil
}

// 只有默认密钥不存在时自动改用密码，显式指定的路径出错时直接报告。
func SelectIdentity(home, path string, forcePassword bool) (*tls.Certificate, error) {
	if forcePassword {
		return nil, nil
	}
	if path != "" {
		return loadIdentity(path)
	}
	key, err := loadIdentity(filepath.Join(home, ".qcsh", IdentityName))
	if os.IsNotExist(err) {
		return nil, nil
	}
	return key, err
}

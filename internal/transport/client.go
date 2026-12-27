package transport

import (
	"context"
	"crypto/sha256"
	"crypto/tls"
	"crypto/x509"
	"encoding/base64"
	"errors"
	"net"
	"time"

	"github.com/apernet/quic-go"
	"github.com/orgmio/qcsh/internal/bbr"
)

// 用公钥而非整张证书计算指纹，沿用原密钥续期时指纹不变。
func Fingerprint(cert *x509.Certificate) string {
	sum := sha256.Sum256(cert.RawSubjectPublicKeyInfo)
	return "SHA256:" + base64.RawStdEncoding.EncodeToString(sum[:])
}

func Dial(ctx context.Context, address string, trust func(string) error) (*quic.Conn, error) {
	return DialIdentity(ctx, address, trust, nil)
}

func DialIdentity(ctx context.Context, address string, trust func(string) error, identity *tls.Certificate) (*quic.Conn, error) {
	host, _, err := net.SplitHostPort(address)
	if err != nil {
		return nil, err
	}
	config := &tls.Config{ServerName: host,
		NextProtos: []string{protocol},
		// 自签证书用下方的有效期检查和公钥指纹核对代替系统 CA 验证。
		InsecureSkipVerify: true,
	}

	config.VerifyPeerCertificate = func(raw [][]byte, _ [][]*x509.Certificate) error {
		if len(raw) == 0 {
			return errors.New("missing server certificate")
		}
		cert, err := x509.ParseCertificate(raw[0])
		if err != nil {
			return err
		}
		return checkValidity(cert)
	}
	if identity != nil {
		config.GetClientCertificate = func(*tls.CertificateRequestInfo) (*tls.Certificate, error) { return identity, nil }
	}
	conn, err := quic.DialAddr(ctx, address, config, &quic.Config{
		ChromeParrot:    true,
		KeepAlivePeriod: 5 * time.Second,
		MaxIdleTimeout:  30 * time.Second,
	})
	if err != nil {
		return nil, err
	}
	// 握手完成后再等待用户确认，核对通过前不开流、不发送应用数据。
	cert := conn.ConnectionState().TLS.PeerCertificates[0]
	if err := trust(Fingerprint(cert)); err != nil {
		conn.CloseWithError(1, "untrusted server")
		return nil, err
	}
	conn.SetCongestionControl(bbr.NewSender(conn.InitialPacketSize()))
	return conn, nil
}

func checkValidity(cert *x509.Certificate) error {
	now := time.Now()
	if now.Before(cert.NotBefore) || now.After(cert.NotAfter) {
		return errors.New("server certificate outside validity period")
	}
	return nil
}

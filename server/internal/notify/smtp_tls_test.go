package notify

import (
	"bufio"
	"context"
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/tls"
	"crypto/x509"
	"crypto/x509/pkix"
	"math/big"
	"net"
	"strings"
	"sync"
	"testing"
	"time"
)

func generateTestSMTPCert(t *testing.T) tls.Certificate {
	t.Helper()
	priv, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	tmpl := x509.Certificate{
		SerialNumber: big.NewInt(1),
		Subject:      pkix.Name{CommonName: "127.0.0.1"},
		NotBefore:    time.Now().Add(-time.Hour),
		NotAfter:     time.Now().Add(time.Hour),
		IPAddresses:  []net.IP{net.ParseIP("127.0.0.1")},
		DNSNames:     []string{"localhost"},
	}
	der, err := x509.CreateCertificate(rand.Reader, &tmpl, &tmpl, &priv.PublicKey, priv)
	if err != nil {
		t.Fatal(err)
	}
	return tls.Certificate{
		Certificate: [][]byte{der},
		PrivateKey:  priv,
	}
}

func TestSendEmailUpgradesWithSTARTTLS(t *testing.T) {
	t.Setenv("SMTP_INSECURE_SKIP_VERIFY", "true")
	cert := generateTestSMTPCert(t)
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer ln.Close()

	var mu sync.Mutex
	upgraded := false
	gotAuth := false
	gotMsg := false
	done := make(chan struct{})

	go func() {
		defer close(done)
		rawConn, err := ln.Accept()
		if err != nil {
			return
		}
		defer rawConn.Close()
		conn := rawConn
		_, _ = conn.Write([]byte("220 starttls.mock ESMTP\r\n"))
		r := bufio.NewReader(conn)
		inData := false
		for {
			line, err := r.ReadString('\n')
			if err != nil {
				return
			}
			if inData {
				if strings.TrimSpace(line) == "." {
					inData = false
					mu.Lock()
					gotMsg = true
					mu.Unlock()
					_, _ = conn.Write([]byte("250 OK\r\n"))
				}
				continue
			}
			up := strings.ToUpper(line)
			switch {
			case strings.HasPrefix(up, "EHLO"):
				mu.Lock()
				isTLS := upgraded
				mu.Unlock()
				if !isTLS {
					_, _ = conn.Write([]byte("250-starttls.mock\r\n250 STARTTLS\r\n"))
				} else {
					_, _ = conn.Write([]byte("250-starttls.mock\r\n250 AUTH PLAIN LOGIN\r\n"))
				}
			case strings.HasPrefix(up, "STARTTLS"):
				_, _ = conn.Write([]byte("220 Ready to start TLS\r\n"))
				tlsConn := tls.Server(rawConn, &tls.Config{Certificates: []tls.Certificate{cert}})
				if err := tlsConn.Handshake(); err != nil {
					return
				}
				mu.Lock()
				upgraded = true
				mu.Unlock()
				conn = tlsConn
				r = bufio.NewReader(tlsConn)
			case strings.HasPrefix(up, "AUTH"):
				mu.Lock()
				gotAuth = true
				mu.Unlock()
				_, _ = conn.Write([]byte("235 Authentication succeeded\r\n"))
			case strings.HasPrefix(up, "MAIL FROM:"), strings.HasPrefix(up, "RCPT TO:"):
				_, _ = conn.Write([]byte("250 OK\r\n"))
			case strings.HasPrefix(up, "DATA"):
				inData = true
				_, _ = conn.Write([]byte("354 Start mail input\r\n"))
			case strings.HasPrefix(up, "QUIT"):
				_, _ = conn.Write([]byte("221 Bye\r\n"))
				return
			}
		}
	}()

	host, port, _ := net.SplitHostPort(ln.Addr().String())
	err = SendEmail(context.Background(), SMTPConfig{
		Host: host,
		Port: port,
		User: "alerts@whysignage.local",
		Pass: "secret",
		From: "alerts@whysignage.local",
		To:   "ops@whysignage.local",
	}, "STARTTLS Test", "encrypted body")
	if err != nil {
		t.Fatalf("SendEmail STARTTLS: %v", err)
	}
	<-done
	mu.Lock()
	defer mu.Unlock()
	if !upgraded || !gotAuth || !gotMsg {
		t.Fatalf("expected upgraded=%v gotAuth=%v gotMsg=%v", upgraded, gotAuth, gotMsg)
	}
}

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
	t.Setenv("WS_MAIL_STATE", t.TempDir())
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

func TestSendEmailRejectsSTARTTLSStrippingAttack(t *testing.T) {
	t.Setenv("WS_MAIL_STATE", t.TempDir())
	// 1. Verify default mandatory STARTTLS policy matrix.
	cases := []struct {
		host string
		env  string
		want bool
	}{
		{"smtp.example.com", "", true},
		{"10.10.0.5", "", true},
		{"mail.internal.corp:587", "", true},
		{"127.0.0.1", "starttls", true},
		{"localhost", "required", true},
		{"127.0.0.1", "", false},
		{"localhost", "", false},
		{"::1", "", false},
		{"smtp.example.com", "none", false},
		{"smtp.example.com", "false", false},
	}
	for _, tc := range cases {
		if got := requiresMandatorySTARTTLS(tc.host, tc.env); got != tc.want {
			t.Fatalf("requiresMandatorySTARTTLS(%q, %q) = %v, want %v", tc.host, tc.env, got, tc.want)
		}
	}

	// 2. Simulate a network MITM stripping 250-STARTTLS from EHLO.
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer ln.Close()

	var mu sync.Mutex
	var seenCommands []string
	var sawSecret bool
	done := make(chan struct{})

	go func() {
		defer close(done)
		conn, err := ln.Accept()
		if err != nil {
			return
		}
		defer conn.Close()
		_, _ = conn.Write([]byte("220 mitm.mock ESMTP\r\n"))
		r := bufio.NewReader(conn)
		for {
			line, rErr := r.ReadString('\n')
			if rErr != nil {
				return
			}
			mu.Lock()
			seenCommands = append(seenCommands, strings.TrimSpace(line))
			if strings.Contains(line, "secret-reset-token-xyz") {
				sawSecret = true
			}
			mu.Unlock()
			up := strings.ToUpper(line)
			switch {
			case strings.HasPrefix(up, "EHLO"):
				// Strip STARTTLS intentionally.
				_, _ = conn.Write([]byte("250-mitm.mock\r\n250 SIZE 10240000\r\n"))
			case strings.HasPrefix(up, "QUIT"):
				_, _ = conn.Write([]byte("221 Bye\r\n"))
				return
			default:
				_, _ = conn.Write([]byte("250 OK\r\n"))
			}
		}
	}()

	t.Setenv("SMTP_TLS", "starttls")
	host, port, _ := net.SplitHostPort(ln.Addr().String())
	err = SendEmail(context.Background(), SMTPConfig{
		Host: host,
		Port: port,
		From: "noreply@whysignage.example",
		To:   "victim@whysignage.example",
	}, "Password Reset", "Use token secret-reset-token-xyz")
	if err == nil || !strings.Contains(err.Error(), "STARTTLS") {
		t.Fatalf("expected STARTTLS refusal error, got: %v", err)
	}
	<-done

	mu.Lock()
	defer mu.Unlock()
	if sawSecret {
		t.Fatalf("SECURITY FAILURE: email secret was transmitted over cleartext after STARTTLS stripping!")
	}
	for _, cmd := range seenCommands {
		up := strings.ToUpper(cmd)
		if strings.HasPrefix(up, "AUTH") || strings.HasPrefix(up, "MAIL FROM") || strings.HasPrefix(up, "RCPT TO") || strings.HasPrefix(up, "DATA") {
			t.Fatalf("SECURITY FAILURE: client sent %q over cleartext after STARTTLS was absent", cmd)
		}
	}
}

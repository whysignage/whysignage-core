package enterprise

import (
	"bytes"
	"context"
	"crypto/tls"
	"errors"
	"fmt"
	"io"
	"net"
	"strings"
	"time"
)

// LDAPConfig configures an LDAPv3 / Active Directory simple bind authenticator.
type LDAPConfig struct {
	Address        string `json:"address"`          // e.g. "ldap.corp.local:389" or "ldaps.corp.local:636"
	UseTLS         bool   `json:"use_tls"`
	BaseDN         string `json:"base_dn"`          // e.g. "dc=corp,dc=local"
	UserDNTemplate string `json:"user_dn_template"` // e.g. "uid=%s,ou=users,dc=corp,dc=local" or "%s@corp.local"
	EmailDomain    string `json:"email_domain,omitempty"`
}

// AuthenticateLDAP performs an LDAPv3 Simple Bind over TCP or TLS using pure-Go ASN.1 BER encoding.
func AuthenticateLDAP(ctx context.Context, cfg LDAPConfig, username, password string) (SSOIdentity, error) {
	username = strings.TrimSpace(username)
	if cfg.Address == "" || username == "" || password == "" {
		return SSOIdentity{}, errors.New("ldap address, username, and password are required")
	}

	bindDN := username
	if cfg.UserDNTemplate != "" {
		bindDN = fmt.Sprintf(cfg.UserDNTemplate, username)
	} else if cfg.BaseDN != "" && !strings.Contains(username, "=") && !strings.Contains(username, "@") {
		bindDN = fmt.Sprintf("uid=%s,%s", username, cfg.BaseDN)
	}

	var dialer net.Dialer
	conn, err := dialer.DialContext(ctx, "tcp", cfg.Address)
	if err != nil {
		return SSOIdentity{}, err
	}
	if cfg.UseTLS {
		tlsConn := tls.Client(conn, &tls.Config{ServerName: strings.Split(cfg.Address, ":")[0]})
		if err := tlsConn.HandshakeContext(ctx); err != nil {
			_ = conn.Close()
			return SSOIdentity{}, err
		}
		conn = tlsConn
	}
	defer conn.Close()

	if dl, ok := ctx.Deadline(); ok {
		_ = conn.SetDeadline(dl)
	} else {
		_ = conn.SetDeadline(time.Now().Add(8 * time.Second))
	}

	// Build LDAPv3 BindRequest (MessageID=1, Application 0 [0x60], version=3, name, simple auth [0x80])
	bindReq := encodeBERBindRequest(1, bindDN, password)
	if _, err := conn.Write(bindReq); err != nil {
		return SSOIdentity{}, err
	}

	code, msg, err := readBERBindResponse(conn)
	if err != nil {
		return SSOIdentity{}, err
	}
	if code != 0 {
		return SSOIdentity{}, fmt.Errorf("ldap bind failed (resultCode=%d): %s", code, msg)
	}

	email := username
	if !strings.Contains(email, "@") {
		dom := strings.TrimSpace(cfg.EmailDomain)
		if dom == "" {
			dom = "ldap.local"
		}
		email = username + "@" + dom
	}
	return SSOIdentity{
		Email: email,
		Name:  strings.Split(email, "@")[0],
	}, nil
}

func berLen(n int) []byte {
	if n < 128 {
		return []byte{byte(n)}
	}
	if n < 256 {
		return []byte{0x81, byte(n)}
	}
	return []byte{0x82, byte(n >> 8), byte(n)}
}

func wrapBERTLV(tag byte, val []byte) []byte {
	var out bytes.Buffer
	out.WriteByte(tag)
	out.Write(berLen(len(val)))
	out.Write(val)
	return out.Bytes()
}

func encodeBERBindRequest(msgID int, bindDN, password string) []byte {
	var body bytes.Buffer
	body.Write(wrapBERTLV(0x02, []byte{0x03}))            // version = 3
	body.Write(wrapBERTLV(0x04, []byte(bindDN)))        // bind DN octet string
	body.Write(wrapBERTLV(0x80, []byte(password)))      // context-specific [0] simple auth

	var msg bytes.Buffer
	msg.Write(wrapBERTLV(0x02, []byte{byte(msgID)}))    // messageID
	msg.Write(wrapBERTLV(0x60, body.Bytes()))           // APPLICATION 0: BindRequest
	return wrapBERTLV(0x30, msg.Bytes())                // SEQUENCE
}

func readBERBindResponse(r io.Reader) (int, string, error) {
	buf := make([]byte, 512)
	n, err := r.Read(buf)
	if err != nil && err != io.EOF {
		return -1, "", err
	}
	if n < 7 {
		return -1, "", errors.New("truncated LDAP BindResponse")
	}
	data := buf[:n]
	// Find BindResponse APPLICATION 1 tag (0x61) and its ENUMERATED resultCode (0x0A 0x01 <code>)
	idx := bytes.IndexByte(data, 0x61)
	if idx < 0 || idx+4 >= len(data) {
		return -1, "", errors.New("missing LDAP BindResponse")
	}
	sub := data[idx:]
	enumIdx := bytes.Index(sub, []byte{0x0a, 0x01})
	if enumIdx < 0 || enumIdx+2 >= len(sub) {
		return -1, "", errors.New("missing LDAP resultCode")
	}
	return int(sub[enumIdx+2]), "", nil
}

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

// LDAPConfig configures an LDAPv3 / Active Directory simple bind or directory-search authenticator.
type LDAPConfig struct {
	Address        string `json:"address"`          // e.g. "ldap.corp.local:389" or "ldaps.corp.local:636"
	UseTLS         bool   `json:"use_tls"`
	UseStartTLS    bool   `json:"use_starttls,omitempty"`
	BaseDN         string `json:"base_dn"`          // e.g. "dc=corp,dc=local"
	UserDNTemplate string `json:"user_dn_template"` // e.g. "uid=%s,ou=users,dc=corp,dc=local" or "%s@corp.local"
	BindDN         string `json:"bind_dn,omitempty"`
	BindPassword   string `json:"bind_password,omitempty"`
	UserFilter     string `json:"user_filter,omitempty"` // e.g. "(|(uid=%s)(mail=%s)(sAMAccountName=%s))"
	EmailDomain    string `json:"email_domain,omitempty"`
}

// escapeLDAPDNValue escapes RFC 4514 special characters to prevent LDAP DN injection.
func escapeLDAPDNValue(v string) string {
	var b strings.Builder
	for i, r := range v {
		switch r {
		case '\\', ',', '+', '"', '<', '>', ';', '=':
			b.WriteByte('\\')
			b.WriteRune(r)
		case '#':
			if i == 0 {
				b.WriteString(`\#`)
			} else {
				b.WriteRune(r)
			}
		case ' ':
			if i == 0 || i == len(v)-1 {
				b.WriteString(`\ `)
			} else {
				b.WriteByte(' ')
			}
		case 0:
			continue
		default:
			b.WriteRune(r)
		}
	}
	return b.String()
}

// AuthenticateLDAP performs an LDAPv3 Simple Bind over TCP or TLS using pure-Go ASN.1 BER encoding.
func AuthenticateLDAP(ctx context.Context, cfg LDAPConfig, username, password string) (SSOIdentity, error) {
	username = strings.TrimSpace(username)
	if cfg.Address == "" || username == "" || password == "" {
		return SSOIdentity{}, errors.New("ldap address, username, and password are required")
	}

	safeUser := escapeLDAPDNValue(username)
	bindDN := safeUser
	if cfg.UserDNTemplate != "" {
		if strings.Contains(cfg.UserDNTemplate, "%s@") {
			bindDN = fmt.Sprintf(cfg.UserDNTemplate, strings.ReplaceAll(username, "\x00", ""))
		} else {
			bindDN = fmt.Sprintf(cfg.UserDNTemplate, safeUser)
		}
	} else if cfg.BaseDN != "" && !strings.Contains(username, "=") && !strings.Contains(username, "@") {
		bindDN = fmt.Sprintf("uid=%s,%s", safeUser, cfg.BaseDN)
	}

	var dialer net.Dialer
	conn, err := dialer.DialContext(ctx, "tcp", cfg.Address)
	if err != nil {
		return SSOIdentity{}, err
	}
	serverName := strings.Split(cfg.Address, ":")[0]
	if cfg.UseTLS {
		tlsConn := tls.Client(conn, &tls.Config{ServerName: serverName})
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

	if cfg.UseStartTLS && !cfg.UseTLS {
		startTLSReq := encodeBERStartTLSRequest(1)
		if _, err := conn.Write(startTLSReq); err != nil {
			return SSOIdentity{}, err
		}
		code, _, err := readBERExtendedResponse(conn)
		if err != nil || code != 0 {
			return SSOIdentity{}, fmt.Errorf("ldap starttls failed (code=%d): %v", code, err)
		}
		tlsConn := tls.Client(conn, &tls.Config{ServerName: serverName})
		if err := tlsConn.HandshakeContext(ctx); err != nil {
			return SSOIdentity{}, err
		}
		conn = tlsConn
	}

	resolvedEmail := ""
	resolvedName := ""
	var resolvedGroups []string

	if strings.TrimSpace(cfg.BindDN) != "" && strings.TrimSpace(cfg.BaseDN) != "" {
		svcBind := encodeBERBindRequest(2, strings.TrimSpace(cfg.BindDN), cfg.BindPassword)
		if _, err := conn.Write(svcBind); err != nil {
			return SSOIdentity{}, err
		}
		code, msg, err := readBERBindResponse(conn)
		if err != nil || code != 0 {
			return SSOIdentity{}, fmt.Errorf("ldap service bind failed (resultCode=%d): %s %v", code, msg, err)
		}
		attrName := "uid"
		if strings.Contains(strings.ToLower(cfg.UserFilter), "samaccountname") {
			attrName = "sAMAccountName"
		} else if strings.Contains(strings.ToLower(cfg.UserFilter), "mail") {
			attrName = "mail"
		}
		searchReq := encodeBERSearchRequest(3, strings.TrimSpace(cfg.BaseDN), attrName, username)
		if _, err := conn.Write(searchReq); err != nil {
			return SSOIdentity{}, err
		}
		if entryDN, attrs, sErr := readBERSearchEntryAndDone(conn); sErr == nil && entryDN != "" {
			bindDN = entryDN
			if vals := attrs["mail"]; len(vals) > 0 {
				resolvedEmail = vals[0]
			}
			if vals := attrs["displayname"]; len(vals) > 0 {
				resolvedName = vals[0]
			} else if vals := attrs["cn"]; len(vals) > 0 {
				resolvedName = vals[0]
			}
			for _, g := range attrs["memberof"] {
				// Extract CN=... from group DN when present.
				cn := strings.TrimSpace(g)
				if strings.HasPrefix(strings.ToUpper(cn), "CN=") {
					cn = strings.Split(strings.TrimPrefix(cn[3:], ""), ",")[0]
				}
				if cn != "" {
					resolvedGroups = append(resolvedGroups, cn)
				}
			}
		}
	}

	// Build LDAPv3 BindRequest for target user
	bindReq := encodeBERBindRequest(4, bindDN, password)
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

	email := strings.TrimSpace(resolvedEmail)
	if email == "" {
		email = username
		if !strings.Contains(email, "@") {
			dom := strings.TrimSpace(cfg.EmailDomain)
			if dom == "" {
				dom = "ldap.local"
			}
			email = username + "@" + dom
		}
	}
	name := strings.TrimSpace(resolvedName)
	if name == "" {
		name = strings.Split(email, "@")[0]
	}
	return SSOIdentity{
		Email:  email,
		Name:   name,
		Groups: resolvedGroups,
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
	hdr := make([]byte, 2)
	if _, err := io.ReadFull(r, hdr); err != nil {
		return -1, "", errors.New("truncated LDAP BindResponse")
	}
	var payloadLen int
	if hdr[1]&0x80 == 0 {
		payloadLen = int(hdr[1])
	} else {
		lenOctets := int(hdr[1] & 0x7f)
		if lenOctets == 0 || lenOctets > 3 {
			return -1, "", errors.New("invalid BER length in LDAP BindResponse")
		}
		lb := make([]byte, lenOctets)
		if _, err := io.ReadFull(r, lb); err != nil {
			return -1, "", errors.New("truncated LDAP BindResponse length")
		}
		for _, b := range lb {
			payloadLen = (payloadLen << 8) | int(b)
		}
	}
	if payloadLen < 5 || payloadLen > 64<<10 {
		return -1, "", errors.New("invalid LDAP BindResponse frame size")
	}
	data := make([]byte, payloadLen)
	if _, err := io.ReadFull(r, data); err != nil {
		return -1, "", errors.New("truncated LDAP BindResponse body")
	}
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

func encodeBERStartTLSRequest(msgID int) []byte {
	var body bytes.Buffer
	body.Write(wrapBERTLV(0x80, []byte("1.3.6.1.4.1.1466.20037")))
	var msg bytes.Buffer
	msg.Write(wrapBERTLV(0x02, []byte{byte(msgID)}))
	msg.Write(wrapBERTLV(0x77, body.Bytes())) // APPLICATION 23: ExtendedRequest
	return wrapBERTLV(0x30, msg.Bytes())
}

func readBERExtendedResponse(r io.Reader) (int, string, error) {
	frame, err := readBERMessageFrame(r)
	if err != nil {
		return -1, "", err
	}
	idx := bytes.IndexByte(frame, 0x78)
	if idx < 0 {
		return -1, "", errors.New("missing LDAP ExtendedResponse")
	}
	enumIdx := bytes.Index(frame[idx:], []byte{0x0a, 0x01})
	if enumIdx < 0 || enumIdx+2 >= len(frame[idx:]) {
		return -1, "", errors.New("missing ExtendedResponse resultCode")
	}
	return int(frame[idx+enumIdx+2]), "", nil
}

func encodeBERSearchRequest(msgID int, baseDN, attrName, attrVal string) []byte {
	var eqFilter bytes.Buffer
	eqFilter.Write(wrapBERTLV(0x04, []byte(attrName)))
	eqFilter.Write(wrapBERTLV(0x04, []byte(attrVal)))

	var attrs bytes.Buffer
	for _, a := range []string{"mail", "displayName", "cn", "memberOf"} {
		attrs.Write(wrapBERTLV(0x04, []byte(a)))
	}

	var body bytes.Buffer
	body.Write(wrapBERTLV(0x04, []byte(baseDN)))
	body.Write(wrapBERTLV(0x0a, []byte{0x02})) // scope = wholeSubtree
	body.Write(wrapBERTLV(0x0a, []byte{0x00})) // derefAliases = neverDerefAliases
	body.Write(wrapBERTLV(0x02, []byte{0x05})) // sizeLimit = 5
	body.Write(wrapBERTLV(0x02, []byte{0x05})) // timeLimit = 5s
	body.Write(wrapBERTLV(0x01, []byte{0x00})) // typesOnly = false
	body.Write(wrapBERTLV(0xa3, eqFilter.Bytes()))
	body.Write(wrapBERTLV(0x30, attrs.Bytes()))

	var msg bytes.Buffer
	msg.Write(wrapBERTLV(0x02, []byte{byte(msgID)}))
	msg.Write(wrapBERTLV(0x63, body.Bytes())) // APPLICATION 3: SearchRequest
	return wrapBERTLV(0x30, msg.Bytes())
}

func readBERMessageFrame(r io.Reader) ([]byte, error) {
	hdr := make([]byte, 2)
	if _, err := io.ReadFull(r, hdr); err != nil {
		return nil, err
	}
	var payloadLen int
	if hdr[1]&0x80 == 0 {
		payloadLen = int(hdr[1])
	} else {
		lenOctets := int(hdr[1] & 0x7f)
		if lenOctets == 0 || lenOctets > 3 {
			return nil, errors.New("invalid BER length")
		}
		lb := make([]byte, lenOctets)
		if _, err := io.ReadFull(r, lb); err != nil {
			return nil, err
		}
		for _, b := range lb {
			payloadLen = (payloadLen << 8) | int(b)
		}
	}
	if payloadLen <= 0 || payloadLen > 128<<10 {
		return nil, errors.New("invalid BER frame size")
	}
	data := make([]byte, payloadLen)
	if _, err := io.ReadFull(r, data); err != nil {
		return nil, err
	}
	return data, nil
}

func readBERTLV(buf []byte) (byte, []byte, []byte, error) {
	if len(buf) < 2 {
		return 0, nil, nil, errors.New("truncated TLV")
	}
	tag := buf[0]
	idx := 1
	l := int(buf[idx])
	idx++
	if l&0x80 != 0 {
		octets := l & 0x7f
		if octets == 0 || octets > 3 || idx+octets > len(buf) {
			return 0, nil, nil, errors.New("invalid TLV length")
		}
		l = 0
		for i := 0; i < octets; i++ {
			l = (l << 8) | int(buf[idx+i])
		}
		idx += octets
	}
	if idx+l > len(buf) {
		return 0, nil, nil, errors.New("truncated TLV value")
	}
	return tag, buf[idx : idx+l], buf[idx+l:], nil
}

func readBERSearchEntryAndDone(r io.Reader) (string, map[string][]string, error) {
	attrs := make(map[string][]string)
	var entryDN string
	for i := 0; i < 10; i++ {
		frame, err := readBERMessageFrame(r)
		if err != nil {
			return entryDN, attrs, err
		}
		if idx := bytes.IndexByte(frame, 0x64); idx >= 0 {
			_, val, _, err := readBERTLV(frame[idx:])
			if err == nil {
				_, dnBytes, rem, err2 := readBERTLV(val)
				if err2 == nil {
					if entryDN == "" {
						entryDN = string(dnBytes)
					}
					_, attrSeq, _, err3 := readBERTLV(rem)
					if err3 == nil {
						for len(attrSeq) > 0 {
							_, partialAttr, nextAttr, err4 := readBERTLV(attrSeq)
							if err4 != nil {
								break
							}
							attrSeq = nextAttr
							_, nameBytes, valsRem, err5 := readBERTLV(partialAttr)
							if err5 != nil {
								continue
							}
							_, setVal, _, err6 := readBERTLV(valsRem)
							if err6 != nil {
								continue
							}
							key := strings.ToLower(string(nameBytes))
							for len(setVal) > 0 {
								_, vBytes, nextV, err7 := readBERTLV(setVal)
								if err7 != nil {
									break
								}
								setVal = nextV
								attrs[key] = append(attrs[key], string(vBytes))
							}
						}
					}
				}
			}
			continue
		}
		if bytes.IndexByte(frame, 0x65) >= 0 {
			return entryDN, attrs, nil
		}
	}
	return entryDN, attrs, nil
}

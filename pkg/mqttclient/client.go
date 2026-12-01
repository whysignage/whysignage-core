package mqttclient

import (
	"bufio"
	"bytes"
	"context"
	"crypto/tls"
	"encoding/binary"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"strings"
	"sync"
	"time"
)

const maxMQTTFrameBytes = 1 << 20 // 1 MiB safety cap per MQTT frame

// Options configures a pure-Go MQTT 3.1.1 TCP/TLS client.
type Options struct {
	BrokerAddr string
	ClientID   string
	Username   string
	Password   string
	KeepAlive  time.Duration
	UseTLS     bool
	TLSConfig  *tls.Config
}

// Packet represents a simplified decoded MQTT control packet.
type Packet struct {
	Type    byte
	Topic   string
	Payload []byte
}

// Client implements a minimal zero-dependency MQTT 3.1.1 client for telemetry and Home Assistant auto-discovery.
type Client struct {
	opts      Options
	conn      net.Conn
	reader    *bufio.Reader
	mu        sync.Mutex
	nextMsgID uint16
	closed    bool
	stopPing  chan struct{}
}

// Dial connects to the MQTT broker and performs an MQTT 3.1.1 CONNECT/CONNACK handshake.
func Dial(ctx context.Context, opts Options) (*Client, error) {
	addr := strings.TrimSpace(opts.BrokerAddr)
	if addr == "" {
		return nil, errors.New("mqtt broker address is required")
	}
	useTLS := opts.UseTLS
	switch {
	case strings.HasPrefix(strings.ToLower(addr), "mqtts://"):
		addr = addr[len("mqtts://"):]
		useTLS = true
	case strings.HasPrefix(strings.ToLower(addr), "tls://"):
		addr = addr[len("tls://"):]
		useTLS = true
	case strings.HasPrefix(strings.ToLower(addr), "mqtt://"):
		addr = addr[len("mqtt://"):]
	case strings.HasPrefix(strings.ToLower(addr), "tcp://"):
		addr = addr[len("tcp://"):]
	}
	addr = strings.TrimRight(addr, "/")
	if opts.ClientID == "" {
		opts.ClientID = fmt.Sprintf("whysignage-%d", time.Now().UnixNano())
	}
	if opts.KeepAlive <= 0 {
		opts.KeepAlive = 30 * time.Second
	}

	var d net.Dialer
	var conn net.Conn
	var err error
	if useTLS {
		tlsCfg := opts.TLSConfig
		if tlsCfg == nil {
			host, _, _ := net.SplitHostPort(addr)
			tlsCfg = &tls.Config{MinVersion: tls.VersionTLS12, ServerName: host}
		}
		td := tls.Dialer{NetDialer: &d, Config: tlsCfg}
		conn, err = td.DialContext(ctx, "tcp", addr)
	} else {
		conn, err = d.DialContext(ctx, "tcp", addr)
	}
	if err != nil {
		return nil, err
	}
	c := &Client{
		opts:      opts,
		conn:      conn,
		reader:    bufio.NewReader(conn),
		nextMsgID: 1,
		stopPing:  make(chan struct{}),
	}
	if err := c.connect(ctx); err != nil {
		_ = conn.Close()
		return nil, err
	}
	go c.keepaliveLoop()
	return c, nil
}

func (c *Client) keepaliveLoop() {
	interval := c.opts.KeepAlive / 2
	if interval < 2*time.Second {
		interval = 2 * time.Second
	}
	t := time.NewTicker(interval)
	defer t.Stop()
	for {
		select {
		case <-c.stopPing:
			return
		case <-t.C:
			if err := c.Ping(); err != nil {
				return
			}
		}
	}
}

func (c *Client) connect(ctx context.Context) error {
	if dl, ok := ctx.Deadline(); ok {
		_ = c.conn.SetDeadline(dl)
		defer func() { _ = c.conn.SetDeadline(time.Time{}) }()
	}

	var vh bytes.Buffer
	// Protocol Name "MQTT", Level 4 (3.1.1)
	writeMQTTString(&vh, "MQTT")
	vh.WriteByte(0x04)

	var flags byte = 0x02 // Clean Session
	if c.opts.Username != "" {
		flags |= 0x80
	}
	if c.opts.Password != "" {
		flags |= 0x40
	}
	vh.WriteByte(flags)
	_ = binary.Write(&vh, binary.BigEndian, uint16(c.opts.KeepAlive.Seconds()))

	// Payload
	writeMQTTString(&vh, c.opts.ClientID)
	if c.opts.Username != "" {
		writeMQTTString(&vh, c.opts.Username)
	}
	if c.opts.Password != "" {
		writeMQTTString(&vh, c.opts.Password)
	}

	if err := c.writeFrame(0x10, vh.Bytes()); err != nil {
		return err
	}

	pktType, body, err := readFrame(c.reader)
	if err != nil {
		return fmt.Errorf("read connack: %w", err)
	}
	if pktType>>4 != 2 || len(body) < 2 {
		return fmt.Errorf("unexpected packet instead of CONNACK: type=%d", pktType>>4)
	}
	if body[1] != 0 {
		return fmt.Errorf("mqtt broker rejected connect with return code %d", body[1])
	}
	return nil
}

// Publish sends a QoS 0 PUBLISH frame to the specified topic.
func (c *Client) Publish(ctx context.Context, topic string, payload []byte, retain bool) error {
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.closed {
		return errors.New("mqtt client closed")
	}
	if dl, ok := ctx.Deadline(); ok {
		_ = c.conn.SetWriteDeadline(dl)
		defer func() { _ = c.conn.SetWriteDeadline(time.Time{}) }()
	}

	var body bytes.Buffer
	writeMQTTString(&body, topic)
	body.Write(payload)

	var header byte = 0x30
	if retain {
		header |= 0x01
	}
	return c.writeFrame(header, body.Bytes())
}

// Subscribe sends a QoS 0 SUBSCRIBE request for the topic filter and awaits SUBACK.
func (c *Client) Subscribe(ctx context.Context, topicFilter string) error {
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.closed {
		return errors.New("mqtt client closed")
	}
	if dl, ok := ctx.Deadline(); ok {
		_ = c.conn.SetDeadline(dl)
		defer func() { _ = c.conn.SetDeadline(time.Time{}) }()
	}

	msgID := c.nextMsgID
	c.nextMsgID++
	if c.nextMsgID == 0 {
		c.nextMsgID = 1
	}

	var body bytes.Buffer
	_ = binary.Write(&body, binary.BigEndian, msgID)
	writeMQTTString(&body, topicFilter)
	body.WriteByte(0x00) // Max QoS 0

	if err := c.writeFrame(0x82, body.Bytes()); err != nil {
		return err
	}
	pktType, resp, err := readFrame(c.reader)
	if err != nil {
		return err
	}
	if pktType>>4 != 9 || len(resp) < 3 {
		return fmt.Errorf("expected SUBACK, got packet type %d", pktType>>4)
	}
	return nil
}

// Ping sends an MQTT PINGREQ packet.
func (c *Client) Ping() error {
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.closed {
		return errors.New("mqtt client closed")
	}
	return c.writeFrame(0xC0, nil)
}

// ReadPacket reads the next incoming non-keepalive MQTT packet from the broker.
func (c *Client) ReadPacket() (Packet, error) {
	for {
		hdr, body, err := readFrame(c.reader)
		if err != nil {
			return Packet{}, err
		}
		typ := hdr >> 4
		if typ == 13 { // PINGRESP
			continue
		}
		pkt := Packet{Type: typ}
		if typ == 3 && len(body) >= 2 {
			tLen := int(binary.BigEndian.Uint16(body[:2]))
			if 2+tLen <= len(body) {
				pkt.Topic = string(body[2 : 2+tLen])
				offset := 2 + tLen
				// QoS 1/2 carries a 2-byte Packet Identifier after topic
				if (hdr&0x06) != 0 && offset+2 <= len(body) {
					offset += 2
				}
				pkt.Payload = append([]byte(nil), body[offset:]...)
			}
		} else {
			pkt.Payload = body
		}
		return pkt, nil
	}
}

// Close sends DISCONNECT and closes the underlying TCP socket.
func (c *Client) Close() error {
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.closed {
		return nil
	}
	c.closed = true
	if c.stopPing != nil {
		close(c.stopPing)
	}
	_ = c.writeFrame(0xE0, nil)
	return c.conn.Close()
}

func (c *Client) writeFrame(header byte, body []byte) error {
	var pkt bytes.Buffer
	pkt.WriteByte(header)
	writeRemainingLength(&pkt, len(body))
	pkt.Write(body)
	_, err := c.conn.Write(pkt.Bytes())
	return err
}

func writeMQTTString(buf *bytes.Buffer, s string) {
	_ = binary.Write(buf, binary.BigEndian, uint16(len(s)))
	buf.WriteString(s)
}

func writeRemainingLength(buf *bytes.Buffer, x int) {
	for {
		encodedByte := byte(x % 128)
		x /= 128
		if x > 0 {
			encodedByte |= 128
		}
		buf.WriteByte(encodedByte)
		if x == 0 {
			break
		}
	}
}

func readFrame(r *bufio.Reader) (byte, []byte, error) {
	hdr, err := r.ReadByte()
	if err != nil {
		return 0, nil, err
	}
	var mult int = 1
	var remLen int
	for i := 0; i < 4; i++ {
		b, err := r.ReadByte()
		if err != nil {
			return 0, nil, err
		}
		remLen += int(b&127) * mult
		if remLen > maxMQTTFrameBytes {
			return 0, nil, fmt.Errorf("mqtt frame exceeds max allowed size (%d bytes)", remLen)
		}
		if (b & 128) == 0 {
			break
		}
		mult *= 128
	}
	if remLen > maxMQTTFrameBytes {
		return 0, nil, fmt.Errorf("mqtt frame exceeds max allowed size (%d bytes)", remLen)
	}
	body := make([]byte, remLen)
	if _, err := io.ReadFull(r, body); err != nil {
		return 0, nil, err
	}
	return hdr, body, nil
}

// HomeAssistantDiscoveryPayload builds Home Assistant MQTT Auto-Discovery configs for a WhySignage player.
func HomeAssistantDiscoveryPayload(deviceID, deviceName, baseTopic string) map[string]map[string]any {
	if baseTopic == "" {
		baseTopic = "whysignage/" + deviceID
	}
	dev := map[string]any{
		"identifiers":  []string{"whysignage_" + deviceID},
		"name":         deviceName,
		"manufacturer": "WhySignage",
		"model":        "Digital Signage Player",
	}
	return map[string]map[string]any{
		"homeassistant/switch/" + deviceID + "/display/config": {
			"name":          deviceName + " Display",
			"unique_id":     "whysignage_" + deviceID + "_display",
			"state_topic":   baseTopic + "/power/state",
			"command_topic": baseTopic + "/power/set",
			"payload_on":    "ON",
			"payload_off":   "OFF",
			"device":        dev,
		},
		"homeassistant/sensor/" + deviceID + "/status/config": {
			"name":           deviceName + " Status",
			"unique_id":      "whysignage_" + deviceID + "_status",
			"state_topic":    baseTopic + "/telemetry/state",
			"value_template": "{{ value_json.status }}",
			"device":         dev,
		},
	}
}

// PublishAutoDiscovery publishes Home Assistant discovery entities to an already-connected Client.
func PublishAutoDiscovery(ctx context.Context, client *Client, deviceID, deviceName, baseTopic string) error {
	configs := HomeAssistantDiscoveryPayload(deviceID, deviceName, baseTopic)
	for topic, cfg := range configs {
		raw, err := json.Marshal(cfg)
		if err != nil {
			return err
		}
		if err := client.Publish(ctx, topic, raw, true); err != nil {
			return err
		}
	}
	return nil
}

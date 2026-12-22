package plugin

import (
	"context"
	"crypto/tls"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/url"
	"strings"
	"sync"
	"time"

	"github.com/tetratelabs/wazero"
	"github.com/tetratelabs/wazero/api"
	"github.com/tetratelabs/wazero/imports/wasi_snapshot_preview1"
	"github.com/whysignage/whysignage-core/pkg/mqttclient"
	"github.com/whysignage/whysignage-core/pkg/netguard"
)

// HostEvent represents an event emitted by a sandboxed WASM plugin.
type HostEvent struct {
	PluginID string
	Name     string
	Payload  string
}

// HostLog represents a log entry emitted by a sandboxed WASM plugin.
type HostLog struct {
	PluginID string
	Level    int32
	Message  string
}

// MQTTPublishRecord tracks an MQTT publish invoked by a sandboxed WASM plugin.
type MQTTPublishRecord struct {
	PluginID string
	Broker   string
	Topic    string
	Payload  string
}

// MediaIngestHandler ingests a fetched media URL into workspace CAS storage.
type MediaIngestHandler func(ctx context.Context, pluginID, rawURL, title string) error

// Runtime executes WhySignage backend plugins inside an isolated Wazero WebAssembly sandbox.
type Runtime struct {
	mu               sync.RWMutex
	kv               map[string]map[string]string
	logs             []HostLog
	events           []HostEvent
	mqttMessages     []MQTTPublishRecord
	allowPrivateHTTP bool
	httpClient       *http.Client
	mediaIngestFn    MediaIngestHandler
	allowed          map[string]bool
	maxHostCalls     int
	hostCalls        int
}

// NewRuntime creates a new Wazero plugin sandbox runtime.
func NewRuntime() *Runtime {
	return &Runtime{
		kv:         make(map[string]map[string]string),
		httpClient: netguard.NewHTTPClient(5*time.Second, netguard.AllowPrivateURLs()),
	}
}

// RestrictCapabilities binds the runtime to the installed manifest and gives
// each invocation a bounded aggregate host call budget.
func (r *Runtime) RestrictCapabilities(perms []string) {
	r.allowed = make(map[string]bool, len(perms))
	for _, p := range perms {
		r.allowed[p] = true
	}
	r.maxHostCalls = 128
}

func (r *Runtime) allowHostCall(permission string, lengths ...uint32) bool {
	for _, n := range lengths {
		if n > 256<<10 {
			return false
		}
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	if r.allowed != nil && permission != "" && !r.allowed[permission] {
		return false
	}
	if r.maxHostCalls > 0 && r.hostCalls >= r.maxHostCalls {
		return false
	}
	r.hostCalls++
	return true
}

// SetAllowPrivateHTTP allows ws_http_fetch to target loopback/private hosts (for local tests/bridges).
func (r *Runtime) SetAllowPrivateHTTP(allow bool) {
	r.mu.Lock()
	r.allowPrivateHTTP = allow
	r.httpClient = netguard.NewHTTPClient(5*time.Second, allow || netguard.AllowPrivateURLs())
	r.mu.Unlock()
}

// SetMediaIngestHandler registers a callback executed by ws_ingest_media host imports.
func (r *Runtime) SetMediaIngestHandler(fn MediaIngestHandler) {
	r.mu.Lock()
	r.mediaIngestFn = fn
	r.mu.Unlock()
}

// MQTTMessages returns recorded MQTT publishes executed during this runtime lifecycle.
func (r *Runtime) MQTTMessages() []MQTTPublishRecord {
	r.mu.RLock()
	defer r.mu.RUnlock()
	out := make([]MQTTPublishRecord, len(r.mqttMessages))
	copy(out, r.mqttMessages)
	return out
}

// KVNamespace returns a copy of the isolated KV map (`plugin_<id>_*`) for pluginID.
func (r *Runtime) KVNamespace(pluginID string) map[string]string {
	r.mu.RLock()
	defer r.mu.RUnlock()
	out := make(map[string]string)
	for k, v := range r.kv[pluginID] {
		out[k] = v
	}
	return out
}

// SeedKV pre-populates the isolated KV namespace for pluginID before LoadAndInit executes.
func (r *Runtime) SeedKV(pluginID string, initial map[string]string) {
	if pluginID == "" || len(initial) == 0 {
		return
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	if r.kv[pluginID] == nil {
		r.kv[pluginID] = make(map[string]string, len(initial))
	}
	for k, v := range initial {
		r.kv[pluginID][k] = v
	}
}

// Logs returns captured host logs.
func (r *Runtime) Logs() []HostLog {
	r.mu.RLock()
	defer r.mu.RUnlock()
	out := make([]HostLog, len(r.logs))
	copy(out, r.logs)
	return out
}

// Events returns captured host events.
func (r *Runtime) Events() []HostEvent {
	r.mu.RLock()
	defer r.mu.RUnlock()
	out := make([]HostEvent, len(r.events))
	copy(out, r.events)
	return out
}

// LoadAndInit instantiates a WASM plugin module with memory limits and invokes plugin_init().
func (r *Runtime) LoadAndInit(ctx context.Context, pluginID string, wasmBytes []byte, memoryLimitMB int) (int32, error) {
	return r.runModule(ctx, pluginID, wasmBytes, memoryLimitMB, nil)
}

// InvokeEvent initializes the WASM module and invokes plugin_on_event if exported.
// Supports both 4-arg (namePtr, nameLen, payloadPtr, payloadLen) and legacy 2-arg (ptr, len) signatures.
func (r *Runtime) InvokeEvent(ctx context.Context, pluginID string, wasmBytes []byte, memoryLimitMB int, eventJSON string) (int32, error) {
	return r.runModule(ctx, pluginID, wasmBytes, memoryLimitMB, func(callCtx context.Context, mod api.Module) (int32, error) {
		onEv := mod.ExportedFunction("plugin_on_event")
		if onEv == nil {
			return 0, nil
		}
		mem := mod.Memory()
		if mem == nil {
			return -1, errors.New("plugin memory not exported")
		}
		var allocFn api.Function
		for _, name := range []string{"alloc", "ws_malloc", "malloc"} {
			if fn := mod.ExportedFunction(name); fn != nil {
				allocFn = fn
				break
			}
		}
		deallocFn := mod.ExportedFunction("dealloc")
		allocBytes := func(data []byte, fallbackPtr uint32) (uint32, bool, error) {
			if len(data) == 0 {
				return 0, false, nil
			}
			ptr := fallbackPtr
			allocated := false
			if allocFn != nil {
				if allocRes, aErr := allocFn.Call(callCtx, uint64(len(data))); aErr == nil && len(allocRes) > 0 && allocRes[0] > 0 {
					ptr = uint32(allocRes[0])
					allocated = true
				}
			}
			if !mem.Write(ptr, data) {
				if allocated && deallocFn != nil {
					_, _ = deallocFn.Call(callCtx, uint64(ptr))
				}
				return 0, false, errors.New("failed writing event payload to wasm memory")
			}
			return ptr, allocated, nil
		}
		freePtr := func(ptr uint32, allocated bool) {
			if allocated && deallocFn != nil && ptr != 0 {
				_, _ = deallocFn.Call(callCtx, uint64(ptr))
			}
		}

		evBytes := []byte(eventJSON)
		var res []uint64
		var err error
		if len(onEv.Definition().ParamTypes()) == 4 {
			eventName := extractEventName(evBytes)
			nameBytes := []byte(eventName)
			namePtr, nameAlloc, nErr := allocBytes(nameBytes, 4096)
			if nErr != nil {
				return -1, nErr
			}
			defer freePtr(namePtr, nameAlloc)

			fallbackPayloadPtr := uint32(4096 + len(nameBytes) + 16)
			payloadPtr, payloadAlloc, pErr := allocBytes(evBytes, fallbackPayloadPtr)
			if pErr != nil {
				return -1, pErr
			}
			defer freePtr(payloadPtr, payloadAlloc)

			res, err = onEv.Call(
				callCtx,
				uint64(namePtr),
				uint64(len(nameBytes)),
				uint64(payloadPtr),
				uint64(len(evBytes)),
			)
		} else {
			ptr, ptrAlloc, pErr := allocBytes(evBytes, 4096)
			if pErr != nil {
				return -1, pErr
			}
			defer freePtr(ptr, ptrAlloc)

			res, err = onEv.Call(callCtx, uint64(ptr), uint64(len(evBytes)))
		}
		if err != nil {
			return -1, err
		}
		if len(res) == 0 {
			return 0, nil
		}
		return int32(res[0]), nil
	})
}

func extractEventName(eventJSON []byte) string {
	var parsed map[string]any
	if err := json.Unmarshal(eventJSON, &parsed); err == nil {
		for _, k := range []string{"name", "event", "type"} {
			if s, ok := parsed[k].(string); ok && strings.TrimSpace(s) != "" {
				return strings.TrimSpace(s)
			}
		}
	}
	return "event"
}

func isPrivateOrBlockedHost(rawHost string) bool {
	host := rawHost
	if h, _, err := net.SplitHostPort(rawHost); err == nil {
		host = h
	}
	host = strings.Trim(host, "[]")
	if strings.EqualFold(host, "localhost") || host == "" {
		return true
	}
	if ip := net.ParseIP(host); ip != nil {
		return ip.IsLoopback() || ip.IsPrivate() || ip.IsLinkLocalUnicast() || ip.IsLinkLocalMulticast() || ip.IsUnspecified() || ip.IsMulticast()
	}
	ips, err := net.LookupIP(host)
	if err != nil || len(ips) == 0 {
		return true
	}
	for _, ip := range ips {
		if ip.IsLoopback() || ip.IsPrivate() || ip.IsLinkLocalUnicast() || ip.IsLinkLocalMulticast() || ip.IsUnspecified() || ip.IsMulticast() {
			return true
		}
	}
	return false
}

func (r *Runtime) runModule(
	ctx context.Context,
	pluginID string,
	wasmBytes []byte,
	memoryLimitMB int,
	postInit func(context.Context, api.Module) (int32, error),
) (int32, error) {
	execCtx, cancel := context.WithTimeout(ctx, 5*time.Second)
	defer cancel()
	ctx = execCtx
	if pluginID == "" {
		return -1, errors.New("pluginID is required")
	}
	if memoryLimitMB <= 0 {
		memoryLimitMB = 16
	}
	// Each WASM page is 64KiB -> 16 pages per MiB.
	maxPages := uint32(min(memoryLimitMB, 128) * 16)
	cfg := wazero.NewRuntimeConfig()
	// The bundled Go connectors do short network-bound work. Avoid compiling
	// multi-megabyte modules on every event within the five-second deadline.
	switch pluginID {
	case "com.whysignage.home-assistant", "com.whysignage.n8n", "com.whysignage.nextcloud":
		cfg = wazero.NewRuntimeConfigInterpreter()
	}
	cfg = cfg.WithMemoryLimitPages(maxPages).WithCloseOnContextDone(true)
	rt := wazero.NewRuntimeWithConfig(ctx, cfg)
	defer rt.Close(ctx)

	if _, err := wasi_snapshot_preview1.Instantiate(ctx, rt); err != nil {
		return -1, fmt.Errorf("instantiate wasi_snapshot_preview1: %w", err)
	}

	_, err := rt.NewHostModuleBuilder("whysignage").
		NewFunctionBuilder().
		WithFunc(func(ctx context.Context, mod api.Module, level int32, ptr, length uint32) {
			if !r.allowHostCall("", length) {
				return
			}
			mem := mod.Memory()
			if mem == nil {
				return
			}
			buf, ok := mem.Read(ptr, length)
			if !ok {
				return
			}
			r.mu.Lock()
			r.logs = append(r.logs, HostLog{PluginID: pluginID, Level: level, Message: string(buf)})
			r.mu.Unlock()
		}).
		Export("ws_log").
		NewFunctionBuilder().
		WithFunc(func(ctx context.Context, mod api.Module, keyPtr, keyLen, outPtr, outCap uint32) int32 {
			if !r.allowHostCall("storage.kv", keyLen) {
				return -1
			}
			mem := mod.Memory()
			if mem == nil {
				return -1
			}
			kb, ok := mem.Read(keyPtr, keyLen)
			if !ok {
				return -1
			}
			r.mu.RLock()
			val, exists := r.kv[pluginID][string(kb)]
			r.mu.RUnlock()
			if !exists {
				return -1
			}
			vb := []byte(val)
			if uint32(len(vb)) > outCap {
				return -2
			}
			if !mem.Write(outPtr, vb) {
				return -1
			}
			return int32(len(vb))
		}).
		Export("ws_kv_get").
		NewFunctionBuilder().
		WithFunc(func(ctx context.Context, mod api.Module, keyPtr, keyLen, valPtr, valLen uint32) int32 {
			if !r.allowHostCall("storage.kv", keyLen, valLen) {
				return -1
			}
			mem := mod.Memory()
			if mem == nil {
				return -1
			}
			kb, ok := mem.Read(keyPtr, keyLen)
			if !ok {
				return -1
			}
			vb, ok := mem.Read(valPtr, valLen)
			if !ok {
				return -1
			}
			r.mu.Lock()
			if r.kv[pluginID] == nil {
				r.kv[pluginID] = make(map[string]string)
			}
			r.kv[pluginID][string(kb)] = string(vb)
			r.mu.Unlock()
			return 0
		}).
		Export("ws_kv_set").
		NewFunctionBuilder().
		WithFunc(func(ctx context.Context, mod api.Module, namePtr, nameLen, payPtr, payLen uint32) int32 {
			if !r.allowHostCall("events.emit", nameLen, payLen) {
				return -1
			}
			mem := mod.Memory()
			if mem == nil {
				return -1
			}
			nb, ok := mem.Read(namePtr, nameLen)
			if !ok {
				return -1
			}
			pb, ok := mem.Read(payPtr, payLen)
			if !ok {
				return -1
			}
			r.mu.Lock()
			r.events = append(r.events, HostEvent{PluginID: pluginID, Name: string(nb), Payload: string(pb)})
			r.mu.Unlock()
			return 0
		}).
		Export("ws_emit_event").
		NewFunctionBuilder().
		WithFunc(func(ctx context.Context, mod api.Module, methodPtr, methodLen, urlPtr, urlLen, bodyPtr, bodyLen, outPtr, outCap uint32) int32 {
			if !r.allowHostCall("network.http", methodLen, urlLen, bodyLen) {
				return -1
			}
			mem := mod.Memory()
			if mem == nil {
				return -1
			}
			return r.execWASMHTTP(ctx, pluginID, mod, mem, methodPtr, methodLen, urlPtr, urlLen, 0, 0, bodyPtr, bodyLen, outPtr, outCap, false)
		}).
		Export("ws_http_fetch").
		NewFunctionBuilder().
		WithFunc(func(ctx context.Context, mod api.Module, methodPtr, methodLen, urlPtr, urlLen, hdrPtr, hdrLen, bodyPtr, bodyLen, outPtr, outCap uint32) int32 {
			if !r.allowHostCall("network.http", methodLen, urlLen, hdrLen, bodyLen) {
				return -1
			}
			mem := mod.Memory()
			if mem == nil {
				return -1
			}
			return r.execWASMHTTP(ctx, pluginID, mod, mem, methodPtr, methodLen, urlPtr, urlLen, hdrPtr, hdrLen, bodyPtr, bodyLen, outPtr, outCap, true)
		}).
		Export("ws_http_fetch_ex").
		NewFunctionBuilder().
		WithFunc(func(ctx context.Context, mod api.Module, brokerPtr, brokerLen, topicPtr, topicLen, payPtr, payLen uint32) int32 {
			if !r.allowHostCall("mqtt.publish", brokerLen, topicLen, payLen) {
				return -1
			}
			mem := mod.Memory()
			if mem == nil {
				return -1
			}
			bb, okB := mem.Read(brokerPtr, brokerLen)
			tb, okT := mem.Read(topicPtr, topicLen)
			pb, okP := mem.Read(payPtr, payLen)
			if !okB || !okT || !okP {
				return -1
			}
			return r.execWASMMQTTPublish(ctx, pluginID, strings.TrimSpace(string(bb)), strings.TrimSpace(string(tb)), pb)
		}).
		Export("ws_mqtt_publish").
		NewFunctionBuilder().
		WithFunc(func(ctx context.Context, mod api.Module, urlPtr, urlLen, titlePtr, titleLen uint32) int32 {
			if !r.allowHostCall("media.ingest", urlLen, titleLen) {
				return -1
			}
			mem := mod.Memory()
			if mem == nil {
				return -1
			}
			ub, okU := mem.Read(urlPtr, urlLen)
			if !okU {
				return -1
			}
			var title string
			if titleLen > 0 {
				if tb, okT := mem.Read(titlePtr, titleLen); okT {
					title = strings.TrimSpace(string(tb))
				}
			}
			return r.execWASMIngestMedia(ctx, pluginID, strings.TrimSpace(string(ub)), title)
		}).
		Export("ws_ingest_media").
		Instantiate(ctx)
	if err != nil {
		return -1, fmt.Errorf("instantiate whysignage host module: %w", err)
	}

	compiled, err := rt.CompileModule(ctx, wasmBytes)
	if err != nil {
		return -1, fmt.Errorf("compile plugin wasm: %w", err)
	}
	mod, err := rt.InstantiateModule(ctx, compiled, wazero.NewModuleConfig().WithName(pluginID))
	if err != nil {
		return -1, fmt.Errorf("instantiate plugin wasm: %w", err)
	}
	if wasiInit := mod.ExportedFunction("_initialize"); wasiInit != nil {
		if _, err := wasiInit.Call(ctx); err != nil {
			return -1, fmt.Errorf("wasi _initialize: %w", err)
		}
	}

	initFn := mod.ExportedFunction("plugin_init")
	if initFn == nil {
		return -1, errors.New("plugin_init export not found")
	}
	res, err := initFn.Call(ctx)
	if err != nil {
		return -1, err
	}
	code := int32(0)
	if len(res) > 0 {
		code = int32(res[0])
	}
	if code != 0 {
		return code, nil
	}
	if postInit != nil {
		return postInit(ctx, mod)
	}
	return code, nil
}

func (r *Runtime) execWASMHTTP(
	ctx context.Context,
	pluginID string,
	mod api.Module,
	mem api.Memory,
	methodPtr, methodLen, urlPtr, urlLen, hdrPtr, hdrLen, bodyPtr, bodyLen, outPtr, outCap uint32,
	allowExtended bool,
) int32 {
	methodBytes, okM := mem.Read(methodPtr, methodLen)
	urlBytes, okU := mem.Read(urlPtr, urlLen)
	if !okM || !okU {
		return -1
	}
	method := strings.ToUpper(strings.TrimSpace(string(methodBytes)))
	if method == "" {
		method = http.MethodGet
	}
	if allowExtended {
		if method != http.MethodGet && method != http.MethodPost && method != "PROPFIND" {
			return -1
		}
	} else if method != http.MethodGet && method != http.MethodPost {
		return -1
	}
	rawURL := strings.TrimSpace(string(urlBytes))
	parsedURL, pErr := url.Parse(rawURL)
	if pErr != nil || (parsedURL.Scheme != "http" && parsedURL.Scheme != "https") || parsedURL.Host == "" {
		return -1
	}
	r.mu.RLock()
	allowPriv := r.allowPrivateHTTP || netguard.AllowPrivateURLs()
	client := r.httpClient
	r.mu.RUnlock()
	if !allowPriv && isPrivateOrBlockedHost(parsedURL.Host) {
		r.mu.Lock()
		r.logs = append(r.logs, HostLog{PluginID: pluginID, Level: 3, Message: "ws_http_fetch blocked private host: " + parsedURL.Host})
		r.mu.Unlock()
		return -1
	}
	var customHeaders map[string]string
	if allowExtended && hdrLen > 0 {
		if hdrLen > 64<<10 {
			return -1
		}
		hb, okH := mem.Read(hdrPtr, hdrLen)
		if !okH {
			return -1
		}
		if err := json.Unmarshal(hb, &customHeaders); err != nil {
			return -1
		}
	}
	var reqBody io.Reader
	if bodyLen > 0 && (method == http.MethodPost || (allowExtended && method == "PROPFIND")) {
		if bodyLen > 256<<10 {
			return -1
		}
		bb, okB := mem.Read(bodyPtr, bodyLen)
		if !okB {
			return -1
		}
		reqBody = strings.NewReader(string(bb))
	}
	reqCtx, cancel := context.WithTimeout(ctx, 5*time.Second)
	defer cancel()
	httpReq, hErr := http.NewRequestWithContext(reqCtx, method, rawURL, reqBody)
	if hErr != nil {
		return -1
	}
	if method == http.MethodPost {
		httpReq.Header.Set("Content-Type", "application/json")
	} else if method == "PROPFIND" {
		httpReq.Header.Set("Content-Type", "application/xml")
	}
	for k, v := range customHeaders {
		ck := strings.TrimSpace(k)
		if ck != "" && !strings.EqualFold(ck, "Host") {
			httpReq.Header.Set(ck, v)
		}
	}
	resp, rErr := client.Do(httpReq)
	if rErr != nil {
		r.mu.Lock()
		r.logs = append(r.logs, HostLog{PluginID: pluginID, Level: 3, Message: "ws_http_fetch error: " + rErr.Error()})
		r.mu.Unlock()
		return -1
	}
	defer resp.Body.Close()
	respBytes, readErr := io.ReadAll(io.LimitReader(resp.Body, (1<<20)+1))
	if readErr != nil || len(respBytes) > (1<<20) {
		return -1
	}
	if uint32(len(respBytes)) > outCap {
		return -2
	}
	if len(respBytes) > 0 && !mem.Write(outPtr, respBytes) {
		return -1
	}
	return int32(len(respBytes))
}

func (r *Runtime) execWASMMQTTPublish(ctx context.Context, pluginID, brokerAddr, topic string, payload []byte) int32 {
	if brokerAddr == "" || topic == "" {
		return -1
	}
	hostToCheck := brokerAddr
	for _, prefix := range []string{"mqtts://", "tls://", "mqtt://", "tcp://"} {
		if len(hostToCheck) > len(prefix) && strings.EqualFold(hostToCheck[:len(prefix)], prefix) {
			hostToCheck = hostToCheck[len(prefix):]
			break
		}
	}
	r.mu.RLock()
	allowPriv := r.allowPrivateHTTP || netguard.AllowPrivateURLs()
	r.mu.RUnlock()
	if !allowPriv && isPrivateOrBlockedHost(hostToCheck) {
		r.mu.Lock()
		r.logs = append(r.logs, HostLog{PluginID: pluginID, Level: 3, Message: "ws_mqtt_publish blocked private broker: " + brokerAddr})
		r.mu.Unlock()
		return -1
	}
	pubCtx, cancel := context.WithTimeout(ctx, 5*time.Second)
	defer cancel()
	// Validate the address actually dialed, preserving TLS verification of the original host.
	opts := mqttclient.Options{BrokerAddr: brokerAddr}
	if !allowPriv {
		host, port, err := net.SplitHostPort(hostToCheck)
		if err != nil {
			return -1
		}
		ips, err := net.DefaultResolver.LookupIPAddr(pubCtx, host)
		if err != nil || len(ips) == 0 {
			return -1
		}
		for _, ip := range ips {
			if netguard.IsBlockedIP(ip.IP) {
				return -1
			}
		}
		opts.BrokerAddr = net.JoinHostPort(ips[0].IP.String(), port)
		opts.UseTLS = strings.HasPrefix(strings.ToLower(brokerAddr), "mqtts://") || strings.HasPrefix(strings.ToLower(brokerAddr), "tls://")
		if opts.UseTLS {
			opts.TLSConfig = &tls.Config{ServerName: host, MinVersion: tls.VersionTLS12}
		}
	}
	cli, err := mqttclient.Dial(pubCtx, opts)
	if err != nil {
		r.mu.Lock()
		r.logs = append(r.logs, HostLog{PluginID: pluginID, Level: 3, Message: "ws_mqtt_publish dial error: " + err.Error()})
		r.mu.Unlock()
		return -1
	}
	defer func() { _ = cli.Close() }()
	if err := cli.Publish(pubCtx, topic, payload, true); err != nil {
		r.mu.Lock()
		r.logs = append(r.logs, HostLog{PluginID: pluginID, Level: 3, Message: "ws_mqtt_publish error: " + err.Error()})
		r.mu.Unlock()
		return -1
	}
	r.mu.Lock()
	r.mqttMessages = append(r.mqttMessages, MQTTPublishRecord{
		PluginID: pluginID,
		Broker:   brokerAddr,
		Topic:    topic,
		Payload:  string(payload),
	})
	r.mu.Unlock()
	return 0
}

func (r *Runtime) execWASMIngestMedia(ctx context.Context, pluginID, rawURL, title string) int32 {
	parsed, err := url.Parse(rawURL)
	if err != nil || (parsed.Scheme != "http" && parsed.Scheme != "https") || parsed.Host == "" {
		return -1
	}
	r.mu.RLock()
	allowPriv := r.allowPrivateHTTP || netguard.AllowPrivateURLs()
	fn := r.mediaIngestFn
	r.mu.RUnlock()
	if !allowPriv && isPrivateOrBlockedHost(parsed.Host) {
		r.mu.Lock()
		r.logs = append(r.logs, HostLog{PluginID: pluginID, Level: 3, Message: "ws_ingest_media blocked private host: " + parsed.Host})
		r.mu.Unlock()
		return -1
	}
	if fn == nil {
		return -1
	}
	if err := fn(ctx, pluginID, rawURL, title); err != nil {
		r.mu.Lock()
		r.logs = append(r.logs, HostLog{PluginID: pluginID, Level: 3, Message: "ws_ingest_media error: " + err.Error()})
		r.mu.Unlock()
		return -1
	}
	return 0
}

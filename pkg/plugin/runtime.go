package plugin

import (
	"context"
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

// Runtime executes WhySignage backend plugins inside an isolated Wazero WebAssembly sandbox.
type Runtime struct {
	mu               sync.RWMutex
	kv               map[string]map[string]string
	logs             []HostLog
	events           []HostEvent
	allowPrivateHTTP bool
	httpClient       *http.Client
}

// NewRuntime creates a new Wazero plugin sandbox runtime.
func NewRuntime() *Runtime {
	return &Runtime{
		kv:         make(map[string]map[string]string),
		httpClient: &http.Client{Timeout: 5 * time.Second},
	}
}

// SetAllowPrivateHTTP allows ws_http_fetch to target loopback/private hosts (for local tests/bridges).
func (r *Runtime) SetAllowPrivateHTTP(allow bool) {
	r.mu.Lock()
	r.allowPrivateHTTP = allow
	r.mu.Unlock()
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
	if pluginID == "" {
		return -1, errors.New("pluginID is required")
	}
	if memoryLimitMB <= 0 {
		memoryLimitMB = 16
	}
	// Each WASM page is 64KiB -> 16 pages per MiB.
	maxPages := uint32(memoryLimitMB * 16)
	cfg := wazero.NewRuntimeConfig().WithMemoryLimitPages(maxPages)
	rt := wazero.NewRuntimeWithConfig(ctx, cfg)
	defer rt.Close(ctx)

	if _, err := wasi_snapshot_preview1.Instantiate(ctx, rt); err != nil {
		return -1, fmt.Errorf("instantiate wasi_snapshot_preview1: %w", err)
	}

	_, err := rt.NewHostModuleBuilder("whysignage").
		NewFunctionBuilder().
		WithFunc(func(ctx context.Context, mod api.Module, level int32, ptr, length uint32) {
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
			mem := mod.Memory()
			if mem == nil {
				return -1
			}
			return r.execWASMHTTP(ctx, pluginID, mod, mem, methodPtr, methodLen, urlPtr, urlLen, 0, 0, bodyPtr, bodyLen, outPtr, outCap, false)
		}).
		Export("ws_http_fetch").
		NewFunctionBuilder().
		WithFunc(func(ctx context.Context, mod api.Module, methodPtr, methodLen, urlPtr, urlLen, hdrPtr, hdrLen, bodyPtr, bodyLen, outPtr, outCap uint32) int32 {
			mem := mod.Memory()
			if mem == nil {
				return -1
			}
			return r.execWASMHTTP(ctx, pluginID, mod, mem, methodPtr, methodLen, urlPtr, urlLen, hdrPtr, hdrLen, bodyPtr, bodyLen, outPtr, outCap, true)
		}).
		Export("ws_http_fetch_ex").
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

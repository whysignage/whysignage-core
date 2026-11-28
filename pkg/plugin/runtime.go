package plugin

import (
	"context"
	"errors"
	"fmt"
	"sync"

	"github.com/tetratelabs/wazero"
	"github.com/tetratelabs/wazero/api"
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
	mu     sync.RWMutex
	kv     map[string]map[string]string
	logs   []HostLog
	events []HostEvent
}

// NewRuntime creates a new Wazero plugin sandbox runtime.
func NewRuntime() *Runtime {
	return &Runtime{
		kv: make(map[string]map[string]string),
	}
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
				return -1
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

	initFn := mod.ExportedFunction("plugin_init")
	if initFn == nil {
		return -1, errors.New("plugin_init export not found")
	}
	res, err := initFn.Call(ctx)
	if err != nil {
		return -1, err
	}
	if len(res) == 0 {
		return 0, nil
	}
	return int32(res[0]), nil
}

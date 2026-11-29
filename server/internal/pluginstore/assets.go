package pluginstore

import (
	"bytes"
	"encoding/binary"
	"html"
)

// CatalogAssetFile describes an embedded binary/HTML asset packaged with an OfficialCatalog plugin.
type CatalogAssetFile struct {
	Path     string
	MimeType string
	Content  []byte
}

func uleb128(n uint32) []byte {
	var out []byte
	for {
		b := byte(n & 0x7f)
		n >>= 7
		if n != 0 {
			b |= 0x80
		}
		out = append(out, b)
		if n == 0 {
			break
		}
	}
	return out
}

func wasmSection(id byte, payload []byte) []byte {
	var b bytes.Buffer
	b.WriteByte(id)
	b.Write(uleb128(uint32(len(payload))))
	b.Write(payload)
	return b.Bytes()
}

// BuildOfficialPluginWASM generates a compact valid WebAssembly binary module compatible with pkg/plugin.Runtime.
// It imports whysignage.ws_log and whysignage.ws_kv_set, exports memory + plugin_init()->i32, logs initialization, and writes status=ready.
func BuildOfficialPluginWASM(pluginSlug string) []byte {
	msg := []byte("plugin initialized: " + pluginSlug)
	key := []byte("status")
	val := []byte("ready")

	const (
		msgPtr = uint32(16)
		keyPtr = uint32(256)
		valPtr = uint32(300)
	)

	var mod bytes.Buffer
	mod.Write([]byte{0x00, 0x61, 0x73, 0x6d, 0x01, 0x00, 0x00, 0x00})

	// Type section: type 0 = (i32, i32, i32)->(), type 1 = (i32, i32, i32, i32)->i32, type 2 = ()->i32
	var typeSec bytes.Buffer
	typeSec.WriteByte(3)
	typeSec.Write([]byte{0x60, 3, 0x7f, 0x7f, 0x7f, 0})
	typeSec.Write([]byte{0x60, 4, 0x7f, 0x7f, 0x7f, 0x7f, 1, 0x7f})
	typeSec.Write([]byte{0x60, 0, 1, 0x7f})
	mod.Write(wasmSection(1, typeSec.Bytes()))

	// Import section: whysignage.ws_log (func 0, type 0), whysignage.ws_kv_set (func 1, type 1)
	var impSec bytes.Buffer
	impSec.WriteByte(2)
	writeStr := func(b *bytes.Buffer, s string) {
		b.Write(uleb128(uint32(len(s))))
		b.WriteString(s)
	}
	writeStr(&impSec, "whysignage")
	writeStr(&impSec, "ws_log")
	impSec.Write([]byte{0x00, 0})
	writeStr(&impSec, "whysignage")
	writeStr(&impSec, "ws_kv_set")
	impSec.Write([]byte{0x00, 1})
	mod.Write(wasmSection(2, impSec.Bytes()))

	// Function section: local func 2 -> type 2 (()->i32)
	mod.Write(wasmSection(3, []byte{1, 2}))

	// Memory section: 1 page
	mod.Write(wasmSection(5, []byte{1, 0, 1}))

	// Export section: "memory" (mem 0), "plugin_init" (func 2)
	var expSec bytes.Buffer
	expSec.WriteByte(2)
	writeStr(&expSec, "memory")
	expSec.Write([]byte{0x02, 0})
	writeStr(&expSec, "plugin_init")
	expSec.Write([]byte{0x00, 2})
	mod.Write(wasmSection(7, expSec.Bytes()))

	// Code section: plugin_init body
	var body bytes.Buffer
	body.WriteByte(0) // 0 locals
	writeI32Const := func(v int32) {
		body.WriteByte(0x41)
		// signed LEB128 for small positive ints fits in 1-2 bytes cleanly
		uv := uint32(v)
		for {
			b := byte(uv & 0x7f)
			uv >>= 7
			if (uv == 0 && (b&0x40) == 0) || (uv == ^uint32(0) && (b&0x40) != 0) {
				body.WriteByte(b)
				break
			}
			body.WriteByte(b | 0x80)
		}
	}
	writeI32Const(1)
	writeI32Const(int32(msgPtr))
	writeI32Const(int32(len(msg)))
	body.Write([]byte{0x10, 0}) // call ws_log

	writeI32Const(int32(keyPtr))
	writeI32Const(int32(len(key)))
	writeI32Const(int32(valPtr))
	writeI32Const(int32(len(val)))
	body.Write([]byte{0x10, 1, 0x1a}) // call ws_kv_set + drop

	writeI32Const(0)
	body.WriteByte(0x0b) // end

	var codeSec bytes.Buffer
	codeSec.WriteByte(1)
	codeSec.Write(uleb128(uint32(body.Len())))
	codeSec.Write(body.Bytes())
	mod.Write(wasmSection(10, codeSec.Bytes()))

	// Data section: active segments for msg, key, val
	var dataSec bytes.Buffer
	dataSec.WriteByte(3)
	writeSeg := func(offset uint32, raw []byte) {
		dataSec.WriteByte(0)
		dataSec.WriteByte(0x41)
		// unsigned encode for small <= 512 offset fits 1-2 bytes signed
		uv := offset
		for {
			b := byte(uv & 0x7f)
			uv >>= 7
			if uv == 0 && (b&0x40) == 0 {
				dataSec.WriteByte(b)
				break
			}
			dataSec.WriteByte(b | 0x80)
		}
		dataSec.WriteByte(0x0b)
		dataSec.Write(uleb128(uint32(len(raw))))
		dataSec.Write(raw)
	}
	writeSeg(msgPtr, msg)
	writeSeg(keyPtr, key)
	writeSeg(valPtr, val)
	_ = binary.LittleEndian
	mod.Write(wasmSection(11, dataSec.Bytes()))

	return mod.Bytes()
}

// CatalogPluginAssets synthesizes runnable WASM / Dashboard HTML / Client Widget HTML files
// for built-in OfficialCatalog entries so installed Store plugins work immediately in UI and CAS.
func CatalogPluginAssets(entry CatalogEntry) []CatalogAssetFile {
	var files []CatalogAssetFile
	escName := html.EscapeString(entry.Name)
	escID := html.EscapeString(entry.ID)
	escDesc := html.EscapeString(entry.Description)

	if entry.Manifest.Layers.BackendWASM != nil && entry.Manifest.Layers.BackendWASM.Entrypoint != "" {
		files = append(files, CatalogAssetFile{
			Path:     entry.Manifest.Layers.BackendWASM.Entrypoint,
			MimeType: "application/wasm",
			Content:  BuildOfficialPluginWASM(entry.ID),
		})
	}

	if entry.Manifest.Layers.DashboardUI != nil && entry.Manifest.Layers.DashboardUI.Entrypoint != "" {
		dashHTML := `<!doctype html><html lang="it"><head><meta charset="utf-8"><script src="/api/v1/sdk/whysignage-sdk.js"></script><style>body{margin:0;padding:12px;font-family:system-ui,sans-serif;background:#0f172a;color:#f8fafc;font-size:13px}.card{border:1px solid #334155;border-radius:10px;padding:12px;background:#111827}input,textarea,button{font:inherit}input,textarea{width:100%;box-sizing:border-box;margin:6px 0 10px;padding:6px 8px;border-radius:6px;border:1px solid #475569;background:#020617;color:#f8fafc}button{padding:6px 12px;border:0;border-radius:6px;background:#4f46e5;color:#fff;font-weight:600;cursor:pointer}.msg{margin-top:8px;color:#34d399;font-size:12px}</style></head><body><div class="card"><strong>` + escName + `</strong> <span style="color:#94a3b8">(` + escID + `)</span><p style="color:#cbd5e1;margin:6px 0">` + escDesc + `</p><label for="cfg">Configurazione JSON</label><textarea id="cfg" rows="4">{}</textarea><button id="save" type="button">Salva Configurazione</button><div id="msg" class="msg"></div></div><script>(function(){var cfg=document.getElementById('cfg'),msg=document.getElementById('msg');var qNonce='';try{qNonce=new URLSearchParams(window.location.search).get('nonce')||'';}catch(e){}window.addEventListener('message',function(e){if(e.data&&e.data.type==='whysignage:plugin_config'){if(qNonce&&e.data.nonce&&e.data.nonce!==qNonce)return;cfg.value=JSON.stringify(e.data.config||{},null,2);}});document.getElementById('save').onclick=function(){try{var parsed=JSON.parse(cfg.value||'{}');window.parent.postMessage({type:'whysignage:save_config',plugin_id:'` + escID + `',nonce:qNonce,config:parsed},window.location.origin);msg.textContent='Configurazione inviata alla console';}catch(err){msg.style.color='#fb7185';msg.textContent='JSON non valido';}};window.parent.postMessage({type:'whysignage:request_config',plugin_id:'` + escID + `',nonce:qNonce},window.location.origin);})();</script></body></html>`
		files = append(files, CatalogAssetFile{
			Path:     entry.Manifest.Layers.DashboardUI.Entrypoint,
			MimeType: "text/html; charset=utf-8",
			Content:  []byte(dashHTML),
		})
	}

	if entry.Manifest.Layers.ClientWidget != nil && entry.Manifest.Layers.ClientWidget.Entrypoint != "" {
		widgetHTML := `<!doctype html><html lang="it"><head><meta charset="utf-8"><meta name="viewport" content="width=device-width,initial-scale=1"><script src="/api/v1/device/sdk/whysignage-sdk.js"></script><style>html,body{margin:0;width:100%;height:100%;background:#020617;color:#f8fafc;font-family:system-ui,sans-serif;display:flex;align-items:center;justify-content:center}.panel{padding:24px;border-radius:16px;background:#0f172a;border:1px solid #334155;min-width:280px;max-width:92%;text-align:center;box-shadow:0 12px 32px rgba(0,0,0,.4)}h1{margin:0 0 8px;font-size:20px;color:#38bdf8}p{margin:0;font-size:13px;color:#cbd5e1}.kv{margin-top:12px;font-size:12px;color:#94a3b8;font-family:ui-monospace,monospace}</style></head><body><main class="panel"><h1>` + escName + `</h1><p>` + escDesc + `</p><div id="status" style="margin-top:10px;font-size:12px;color:#34d399">SDK Ready</div><div id="kv" class="kv"></div></main><script>(function(){function refresh(){var s=document.getElementById('status'),kv=document.getElementById('kv'),ws=window.WhySignage;if(s){s.textContent='Connected ('+((ws&&ws.version)||'2.25.0')+')';}if(kv&&ws&&typeof ws.getConfig==='function'){var c=ws.getConfig();if(c&&Object.keys(c).length){kv.textContent=JSON.stringify(c);}}}window.addEventListener('whysignage:ready',refresh);setTimeout(refresh,50);})();</script></body></html>`
		files = append(files, CatalogAssetFile{
			Path:     entry.Manifest.Layers.ClientWidget.Entrypoint,
			MimeType: "text/html; charset=utf-8",
			Content:  []byte(widgetHTML),
		})
	}

	return files
}

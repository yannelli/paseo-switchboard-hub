package hub

import (
	"database/sql"
	"encoding/json"
	"errors"
	"net/http"
	"strings"
)

func (h *Hub) mcp(w http.ResponseWriter, r *http.Request) {
	token, ok := strings.CutPrefix(r.Header.Get("Authorization"), "Bearer ")
	if !ok || !strings.HasPrefix(token, "sb1_") {
		http.Error(w, "Agent token required", 401)
		return
	}
	r.Body = http.MaxBytesReader(w, r.Body, 65536)
	var req struct {
		JSONRPC string
		ID      json.RawMessage
		Method  string
		Params  json.RawMessage
	}
	w.Header().Set("Content-Type", "application/json")
	respond := func(id json.RawMessage, result any, code int, msg string) {
		out := object{"jsonrpc": "2.0", "id": id}
		if code != 0 {
			out["error"] = object{"code": code, "message": msg}
		} else {
			out["result"] = result
		}
		json.NewEncoder(w).Encode(out)
	}
	if decode(r, &req) != nil || req.JSONRPC != "2.0" || req.Method == "" {
		respond(nil, nil, -32600, "Invalid request")
		return
	}
	authenticated := false
	var result any
	var changed []string
	var code int
	var msg string
	err := h.transaction(func(tx *sql.Tx) error {
		if err := checkEnabled(tx); err != nil {
			return err
		}
		d, err := h.identity(tx, token, "", false)
		if err != nil {
			return err
		}
		if !d.MCP {
			return unauthorized
		}
		authenticated = true
		if d.seenDue {
			if err = d.save(tx); err != nil {
				return err
			}
		}
		if req.ID == nil {
			return nil
		}
		switch req.Method {
		case "initialize":
			var init struct{ ProtocolVersion string }
			if json.Unmarshal(req.Params, &init) != nil {
				return invalid
			}
			switch init.ProtocolVersion {
			case "2025-03-26", "2025-06-18", "2025-11-25":
			default:
				init.ProtocolVersion = "2025-11-25"
			}
			result = object{"protocolVersion": init.ProtocolVersion, "capabilities": object{"tools": object{}}, "serverInfo": object{"name": "switchboard", "version": Version}}
		case "ping":
			result = object{}
		case "tools/list":
			result = object{"tools": agentTools(d.disclaimer)}
		case "tools/call":
			var call struct {
				Name      string
				Arguments agentArgs
			}
			if json.Unmarshal(req.Params, &call) != nil {
				code, msg = -32602, "Invalid arguments"
				return nil
			}
			var data object
			data, changed, err = h.agentCall(tx, d, token, call.Name, call.Arguments)
			if err != nil {
				return err
			}
			raw, err := json.Marshal(data)
			if err != nil {
				return err
			}
			result = object{"content": []object{{"type": "text", "text": string(raw)}}, "structuredContent": data}
		default:
			code, msg = -32601, "Method not found"
		}
		return nil
	})
	if err != nil {
		var p *problem
		if !errors.As(err, &p) {
			h.logFailure("MCP", err)
			http.Error(w, "Hub unavailable", 500)
			return
		}
		if !authenticated || p.code >= 500 {
			http.Error(w, p.msg, p.code)
			return
		}
		result = object{"isError": true, "content": []object{{"type": "text", "text": p.msg}}}
	} else {
		for _, id := range changed {
			h.signal(id)
		}
	}
	if req.ID == nil {
		w.WriteHeader(http.StatusAccepted)
		return
	}
	respond(req.ID, result, code, msg)
}

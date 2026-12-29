package main

import (
	_ "embed"
	"encoding/json"
	"errors"
	"net/http"
	"strconv"
	"strings"
)

const apiBase = "/api/v1"

//go:embed agent_help.json
var agentHelp []byte

type agentAPI struct{ agent *deviceAgent }

func newAgentAPI(agent *deviceAgent) http.Handler { return &agentAPI{agent: agent} }

func (h *agentAPI) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Link", `<`+apiBase+`/help>; rel="help"`)
	path := strings.Trim(strings.TrimPrefix(r.URL.Path, apiBase), "/")
	if path == "" || path == "help" {
		if r.Method != http.MethodGet {
			apiMethod(w, "GET")
			return
		}
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write(agentHelp)
		return
	}
	parts := strings.Split(path, "/")
	if parts[0] != "sessions" {
		apiError(w, http.StatusNotFound, "not_found", "unknown endpoint")
		return
	}
	if len(parts) == 1 {
		switch r.Method {
		case http.MethodGet:
			_, out, err := h.agent.list(r.Context(), nil, struct{}{})
			apiReply(w, out, err)
		case http.MethodPost:
			var in deviceOpen
			if !apiDecode(w, r, &in) {
				return
			}
			_, out, err := h.agent.open(r.Context(), nil, in)
			apiReply(w, out, err)
		default:
			apiMethod(w, "GET, POST")
		}
		return
	}
	id := parts[1]
	if id == "" || len(parts) > 3 {
		apiError(w, http.StatusNotFound, "not_found", "unknown endpoint")
		return
	}
	if len(parts) == 2 {
		switch r.Method {
		case http.MethodGet:
			in := interactArgs{ID: id}
			if !apiReadQuery(w, r, &in) {
				return
			}
			_, out, err := h.agent.interact(r.Context(), nil, in)
			apiReply(w, out, err)
		case http.MethodDelete:
			_, out, err := h.agent.close(r.Context(), nil, closeArgs{ID: id})
			apiReply(w, out, err)
		default:
			apiMethod(w, "GET, DELETE")
		}
		return
	}
	switch parts[2] {
	case "interact":
		if r.Method != http.MethodPost {
			apiMethod(w, "POST")
			return
		}
		var in interactArgs
		if !apiDecode(w, r, &in) {
			return
		}
		in.ID = id
		_, out, err := h.agent.interact(r.Context(), nil, in)
		apiReply(w, out, err)
	case "release":
		if r.Method != http.MethodPost {
			apiMethod(w, "POST")
			return
		}
		_, out, err := h.agent.release(r.Context(), nil, closeArgs{ID: id})
		apiReply(w, out, err)
	default:
		apiError(w, http.StatusNotFound, "not_found", "unknown endpoint")
	}
}

func apiDecode(w http.ResponseWriter, r *http.Request, out any) bool {
	if r.Body == nil {
		apiError(w, http.StatusBadRequest, "invalid_json", "request body is required")
		return false
	}
	defer r.Body.Close()
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 64<<10)).Decode(out); err != nil {
		apiError(w, http.StatusBadRequest, "invalid_json", err.Error())
		return false
	}
	return true
}

func apiReadQuery(w http.ResponseWriter, r *http.Request, in *interactArgs) bool {
	q := r.URL.Query()
	for key, dst := range map[string]**int{"since": &in.Since, "wait_ms": &in.WaitMS, "quiet_ms": &in.QuietMS} {
		values, ok := q[key]
		if !ok {
			continue
		}
		if len(values) != 1 {
			apiError(w, http.StatusBadRequest, "invalid_query", "duplicate "+key)
			return false
		}
		n, err := strconv.Atoi(values[0])
		if err != nil {
			apiError(w, http.StatusBadRequest, "invalid_query", "invalid "+key)
			return false
		}
		*dst = &n
	}
	return true
}

func apiReply(w http.ResponseWriter, value any, err error) {
	if err != nil {
		status := http.StatusBadRequest
		if errors.Is(err, noGrant) {
			status = http.StatusNotFound
		}
		if strings.Contains(err.Error(), "pending") {
			status = http.StatusConflict
		}
		apiError(w, status, "operation_failed", err.Error())
		return
	}
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(http.StatusOK)
	_ = json.NewEncoder(w).Encode(value)
}

func apiMethod(w http.ResponseWriter, allow string) {
	w.Header().Set("Allow", allow)
	apiError(w, http.StatusMethodNotAllowed, "method_not_allowed", "method not allowed")
}

func apiError(w http.ResponseWriter, status int, code, message string) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(map[string]any{"error": map[string]string{"code": code, "message": message}})
}

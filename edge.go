package main

import (
	"encoding/json"
	"io"
	"mime"
	"net/http"

	"ui-compare/internal/edge"
)

// A fixed set of actions instead of a CDP proxy. The frontend cannot supply
// a host, an executable, an arbitrary URL, a profile path or browser commands.
func (d *desktop) edgeRequest(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Cache-Control", "no-store")
	input := &edge.Request{}
	action := r.PathValue("action")
	if action != "" {
		switch action {
		case "launch", "connect", "refresh", "new", "focus", "bind", "unbind", "disconnect", "cancel", "probe", "diagnose":
		default:
			http.NotFound(w, r)
			return
		}
		media, _, _ := mime.ParseMediaType(r.Header.Get("Content-Type"))
		dec := json.NewDecoder(http.MaxBytesReader(w, r.Body, 1024))
		dec.DisallowUnknownFields()
		if media != "application/json" || dec.Decode(&input) != nil || input == nil || dec.Decode(new(any)) != io.EOF {
			http.Error(w, "无效的 Edge 请求", http.StatusBadRequest)
			return
		}
		if action == "cancel" {
			d.edge.Cancel()
			w.WriteHeader(http.StatusNoContent)
			return
		}
	} else {
		action = "status"
	}
	state, err := d.edge.Do(r.Context(), action, *input)
	result := struct {
		edge.State
		Error string `json:"error,omitempty"`
	}{State: state}
	w.Header().Set("Content-Type", "application/json")
	if err != nil {
		result.Error = err.Error()
		w.WriteHeader(http.StatusConflict)
	}
	_ = json.NewEncoder(w).Encode(result)
}

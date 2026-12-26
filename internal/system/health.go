// Package system reports on the running application.
package system

import (
	"io"
	"log/slog"
	"net/http"
)

// Health answers the container health check.
func Health(w http.ResponseWriter, _ *http.Request) {
	w.Header().Set("Content-Type", "application/json")
	if _, err := io.WriteString(w, `{"status":"ok"}`); err != nil {
		slog.Warn("write health response", "error", err)
	}
}

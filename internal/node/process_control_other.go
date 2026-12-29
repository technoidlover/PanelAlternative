//go:build !linux

package node

import "net/http"

func handleProcessActions(_ *Reconciler) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Cache-Control", "no-store")
		writeJSON(w, 501, map[string]string{"code": "pidfd_unavailable"})
	}
}

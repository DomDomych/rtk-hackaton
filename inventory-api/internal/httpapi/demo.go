package httpapi

import (
	"context"
	"net/http"

	"rtk-hackaton/inventory-api/internal/inventory"
)

func DemoReset(next http.Handler, reset func(context.Context, string) error) http.Handler {
	mux := http.NewServeMux()
	mux.Handle("/", next)
	mux.HandleFunc("POST /api/inventory/demo/reset", func(w http.ResponseWriter, r *http.Request) {
		var input struct {
			Confirmation string `json:"confirmation"`
			Version      string `json:"expectedVersion"`
		}
		if err := decodeBody(w, r, 1024, &input); err != nil {
			writeServiceError(w, r, err)
			return
		}
		if input.Confirmation != "reset-demo-data" || input.Version == "" {
			writeError(w, r, inventory.CodeInvalidRequest, "Подтвердите очистку тестовых данных", &inventory.Error{Code: inventory.CodeInvalidRequest})
			return
		}
		if err := reset(r.Context(), input.Version); err != nil {
			if inventory.CodeOf(err) == inventory.CodeConflict {
				writeError(w, r, inventory.CodeConflict, inventory.MessageOf(err), err)
			} else {
				writeServiceError(w, r, err)
			}
			return
		}
		w.WriteHeader(http.StatusNoContent)
	})
	return mux
}

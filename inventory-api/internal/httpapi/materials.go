package httpapi

import (
	"net/http"

	"rtk-hackaton/inventory-api/internal/inventory"
)

func handleMaterials(service *inventory.Service) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		state, err := service.WithContext(r.Context()).StateView()
		if err != nil {
			writeServiceError(w, r, err)
			return
		}
		writeJSON(w, http.StatusOK, map[string][]inventory.Material{"materials": state.Materials})
	}
}

func handleMaterialWrite(service *inventory.Service, rename bool) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		var body struct {
			Name            string `json:"name"`
			ExpectedVersion string `json:"expectedVersion"`
		}
		if err := decodeBody(w, r, 4096, &body); err != nil {
			writeServiceError(w, r, err)
			return
		}
		scoped := service.WithContext(r.Context())
		var state inventory.StateView
		var err error
		status := http.StatusCreated
		if rename {
			state, err = scoped.RenameMaterial(r.PathValue("sku"), body.Name, body.ExpectedVersion)
			status = http.StatusOK
		} else {
			state, err = scoped.CreateMaterial(body.Name, body.ExpectedVersion)
		}
		if err != nil {
			writeServiceError(w, r, err)
			return
		}
		writeJSON(w, status, toStateView(state))
	}
}

func handleMaterialDelete(service *inventory.Service) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		state, err := service.WithContext(r.Context()).DeleteMaterial(r.PathValue("sku"), r.URL.Query().Get("expectedVersion"))
		if err != nil {
			writeServiceError(w, r, err)
			return
		}
		writeJSON(w, http.StatusOK, toStateView(state))
	}
}

func handleDeleteRoute(service *inventory.Service) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		version, err := service.WithContext(r.Context()).DeleteRoute(r.PathValue("fromId"), r.PathValue("toId"), r.URL.Query().Get("expectedVersion"))
		if err != nil {
			writeServiceError(w, r, err)
			return
		}
		writeJSON(w, http.StatusOK, map[string]string{"version": version})
	}
}

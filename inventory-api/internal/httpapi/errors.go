package httpapi

import (
	"encoding/json"
	"errors"
	"io"
	"log"
	"net/http"

	"rtk-hackaton/inventory-api/internal/inventory"
)

const (
	defaultBodyLimit = 1 << 20
	importBodyLimit  = 8 << 20
)

var statusByCode = map[string]int{
	inventory.CodeInvalidRequest:        http.StatusBadRequest,
	inventory.CodePayloadTooLarge:       http.StatusRequestEntityTooLarge,
	inventory.CodeMethodNotAllowed:      http.StatusMethodNotAllowed,
	inventory.CodeValidationFailed:      http.StatusUnprocessableEntity,
	inventory.CodeNotFound:              http.StatusNotFound,
	inventory.CodeWarehouseNotFound:     http.StatusNotFound,
	inventory.CodeRouteNotFound:         http.StatusNotFound,
	inventory.CodeRequestNotFound:       http.StatusNotFound,
	inventory.CodeShipmentNotFound:      http.StatusNotFound,
	inventory.CodeWarehouseExists:       http.StatusConflict,
	inventory.CodeStaleVersion:          http.StatusConflict,
	inventory.CodeStalePlan:             http.StatusConflict,
	inventory.CodePlanExpired:           http.StatusGone,
	inventory.CodeInvalidPlan:           http.StatusUnprocessableEntity,
	inventory.CodeRequestNotWaiting:     http.StatusConflict,
	inventory.CodeRequestNotCancellable: http.StatusConflict,
	inventory.CodeShipmentsInTransit:    http.StatusConflict,
	inventory.CodeConflict:              http.StatusConflict,
	inventory.CodeInternal:              http.StatusInternalServerError,
}

func decodeBody(w http.ResponseWriter, r *http.Request, limit int64, target any) error {
	r.Body = http.MaxBytesReader(w, r.Body, limit)
	decoder := json.NewDecoder(r.Body)
	decoder.DisallowUnknownFields()
	if err := decoder.Decode(target); err != nil {
		var maxBytesError *http.MaxBytesError
		if errors.As(err, &maxBytesError) {
			return &inventory.Error{Code: inventory.CodePayloadTooLarge, Message: "Размер запроса превышен"}
		}
		return &inventory.Error{Code: inventory.CodeInvalidRequest, Message: "Некорректный JSON в запросе"}
	}
	if err := decoder.Decode(new(any)); err != io.EOF {
		var maxBytesError *http.MaxBytesError
		if errors.As(err, &maxBytesError) {
			return &inventory.Error{Code: inventory.CodePayloadTooLarge, Message: "Размер запроса превышен"}
		}
		return &inventory.Error{Code: inventory.CodeInvalidRequest, Message: "Ожидался один JSON-документ"}
	}
	return nil
}

func writeJSON(w http.ResponseWriter, status int, value any) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(value)
}

func writeServiceError(w http.ResponseWriter, r *http.Request, err error) {
	code := inventory.CodeOf(err)
	message := inventory.MessageOf(err)
	status, known := statusByCode[code]
	if !known {
		log.Printf("request_id=%s internal_error=%v", requestID(r), err)
		code = inventory.CodeInternal
		message = "Внутренняя ошибка"
		status = http.StatusInternalServerError
	}
	writeJSON(w, status, errorResponse{Error: errorBody{
		Code:      code,
		Message:   message,
		RequestID: requestID(r),
	}})
}

func requestID(r *http.Request) string {
	return r.Header.Get("X-Request-ID")
}

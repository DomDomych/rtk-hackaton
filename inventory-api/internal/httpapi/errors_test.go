package httpapi

import (
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"rtk-hackaton/inventory-api/internal/inventory"
)

func TestErrorsDoNotExposeInternalDetails(t *testing.T) {
	request := httptest.NewRequest(http.MethodGet, "/api/inventory/state", nil)
	request.Header.Set("X-Request-ID", "trace-1")
	for _, failure := range []error{
		&inventory.Error{Code: inventory.CodeValidationFailed, Message: "password=private"},
		errors.New("postgres://secret@database"),
	} {
		recorder := httptest.NewRecorder()
		writeServiceError(recorder, request, failure)
		body := recorder.Body.String()
		if strings.Contains(body, "private") || strings.Contains(body, "secret") || !strings.Contains(body, "trace-1") {
			t.Fatalf("ответ содержит детали: %s", body)
		}
	}
}

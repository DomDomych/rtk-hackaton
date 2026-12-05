package httpapi

import (
	"encoding/json"
	"errors"
	"io"
	"log"
	"mime"
	"net/http"

	"rtk-hackaton/inventory-api/internal/inventory"
)

const (
	defaultBodyLimit = 1 << 20
	importBodyLimit  = 8 << 20
)

var statusByCode = map[string]int{
	inventory.CodeStockExists:           http.StatusConflict,
	inventory.CodeRouteExists:           http.StatusConflict,
	inventory.CodeRequestExists:         http.StatusConflict,
	inventory.CodeInvalidRequest:        http.StatusBadRequest,
	inventory.CodePayloadTooLarge:       http.StatusRequestEntityTooLarge,
	inventory.CodeMethodNotAllowed:      http.StatusMethodNotAllowed,
	inventory.CodeValidationFailed:      http.StatusUnprocessableEntity,
	inventory.CodeNotFound:              http.StatusNotFound,
	inventory.CodeWarehouseNotFound:     http.StatusNotFound,
	inventory.CodeRouteNotFound:         http.StatusNotFound,
	inventory.CodeMaterialNotFound:      http.StatusNotFound,
	inventory.CodeMaterialExists:        http.StatusConflict,
	inventory.CodeMaterialInUse:         http.StatusConflict,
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
	inventory.CodeUnsupportedMediaType:  http.StatusUnsupportedMediaType,
}

var messageByCode = map[string]string{
	inventory.CodeStockExists:           "Материал уже есть на складе. Измените его остаток в таблице",
	inventory.CodeRouteExists:           "Маршрут между этими складами уже существует",
	inventory.CodeRequestExists:         "Заявка с таким номером уже существует",
	inventory.CodeMaterialExists:        "Материал с таким названием уже есть в реестре",
	inventory.CodeMaterialNotFound:      "Материал не найден в реестре",
	inventory.CodeMaterialInUse:         "Материал используется в остатках, заявках или перевозках",
	inventory.CodeUnsupportedMediaType:  "Ожидается файл JSON",
	inventory.CodeInvalidRequest:        "Некорректный запрос",
	inventory.CodePayloadTooLarge:       "Файл слишком большой",
	inventory.CodeMethodNotAllowed:      "Действие не поддерживается",
	inventory.CodeValidationFailed:      "Проверьте введённые данные",
	inventory.CodeNotFound:              "Адрес не найден",
	inventory.CodeWarehouseNotFound:     "Склад не найден",
	inventory.CodeRouteNotFound:         "Маршрут не найден",
	inventory.CodeRequestNotFound:       "Заявка не найдена",
	inventory.CodeShipmentNotFound:      "Перевозка не найдена",
	inventory.CodeWarehouseExists:       "Склад с таким названием или кодом уже существует",
	inventory.CodeStaleVersion:          "Данные изменились. Обновите страницу и повторите действие",
	inventory.CodeStalePlan:             "План устарел. Рассчитайте его заново",
	inventory.CodePlanExpired:           "Срок действия плана истёк",
	inventory.CodeInvalidPlan:           "План нельзя отправить",
	inventory.CodeRequestNotWaiting:     "Заявка больше не ожидает материалы",
	inventory.CodeRequestNotCancellable: "Заявку нельзя отменить в текущем статусе",
	inventory.CodeShipmentsInTransit:    "Сначала примите грузы в пути",
	inventory.CodeConflict:              "Действие противоречит текущему состоянию",
	inventory.CodeInternal:              "Внутренняя ошибка сервера",
}

func decodeBody(w http.ResponseWriter, r *http.Request, limit int64, target any) error {
	if err := requireJSON(r); err != nil {
		return err
	}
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

func requireJSON(r *http.Request) error {
	mediaType, _, err := mime.ParseMediaType(r.Header.Get("Content-Type"))
	if err != nil || mediaType != "application/json" {
		return &inventory.Error{Code: inventory.CodeUnsupportedMediaType, Message: "Ожидается Content-Type: application/json"}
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
	log.Printf("request_id=%s error_code=%s error=%v", requestID(r), code, err)
	status, known := statusByCode[code]
	if !known {
		code = inventory.CodeInternal
		status = http.StatusInternalServerError
	}
	message := messageByCode[code]
	writeJSON(w, status, errorResponse{Error: errorBody{
		Code:      code,
		Message:   message,
		RequestID: requestID(r),
	}})
}

func writeImportError(w http.ResponseWriter, r *http.Request, err error) {
	var failure *inventory.Error
	if errors.As(err, &failure) && (failure.Code == inventory.CodeValidationFailed || failure.Code == inventory.CodeInvalidRequest) {
		detail := []rune(failure.Message)
		if len(detail) > 250 {
			detail = append(detail[:250], '…')
		}
		writeJSON(w, statusByCode[failure.Code], errorResponse{Error: errorBody{
			Code: failure.Code, Message: string(detail), RequestID: requestID(r),
		}})
		return
	}
	writeServiceError(w, r, err)
}

func requestID(r *http.Request) string {
	return r.Header.Get("X-Request-ID")
}

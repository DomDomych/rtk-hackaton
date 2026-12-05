package inventory

import (
	"errors"
	"fmt"
)

const (
	CodeInvalidRequest        = "INVALID_REQUEST"
	CodePayloadTooLarge       = "PAYLOAD_TOO_LARGE"
	CodeUnsupportedMediaType  = "UNSUPPORTED_MEDIA_TYPE"
	CodeMethodNotAllowed      = "METHOD_NOT_ALLOWED"
	CodeValidationFailed      = "VALIDATION_FAILED"
	CodeNotFound              = "NOT_FOUND"
	CodeWarehouseNotFound     = "WAREHOUSE_NOT_FOUND"
	CodeRouteExists           = "ROUTE_EXISTS"
	CodeRequestExists         = "REQUEST_EXISTS"
	CodeRouteNotFound         = "ROUTE_NOT_FOUND"
	CodeMaterialNotFound      = "MATERIAL_NOT_FOUND"
	CodeStockExists           = "STOCK_EXISTS"
	CodeMaterialExists        = "MATERIAL_EXISTS"
	CodeMaterialInUse         = "MATERIAL_IN_USE"
	CodeRequestNotFound       = "REQUEST_NOT_FOUND"
	CodeShipmentNotFound      = "SHIPMENT_NOT_FOUND"
	CodeWarehouseExists       = "WAREHOUSE_EXISTS"
	CodeStaleVersion          = "STALE_VERSION"
	CodeStalePlan             = "STALE_PLAN"
	CodePlanExpired           = "PLAN_EXPIRED"
	CodeInvalidPlan           = "INVALID_PLAN"
	CodeRequestNotWaiting     = "REQUEST_NOT_WAITING"
	CodeRequestNotCancellable = "REQUEST_NOT_CANCELLABLE"
	CodeShipmentsInTransit    = "SHIPMENTS_IN_TRANSIT"
	CodeConflict              = "CONFLICT"
	CodeInternal              = "INTERNAL"
	CodeDependencyUnavailable = "DEPENDENCY_UNAVAILABLE"
)

var ErrDependencyUnavailable = errors.New("inventory storage unavailable")

type Error struct {
	Code    string
	Message string
}

func (e *Error) Error() string {
	return fmt.Sprintf("%s: %s", e.Code, e.Message)
}

func newError(code, message string) *Error {
	return &Error{Code: code, Message: message}
}

func CodeOf(err error) string {
	var appErr *Error
	if errors.As(err, &appErr) {
		return appErr.Code
	}
	if errors.Is(err, ErrDependencyUnavailable) {
		return CodeDependencyUnavailable
	}
	return CodeInternal
}

func MessageOf(err error) string {
	var appErr *Error
	if errors.As(err, &appErr) {
		return appErr.Message
	}
	if errors.Is(err, ErrDependencyUnavailable) {
		return "Хранилище недоступно"
	}
	return "Внутренняя ошибка"
}

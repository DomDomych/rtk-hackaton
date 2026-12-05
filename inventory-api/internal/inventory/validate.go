package inventory

import (
	"fmt"
	"strconv"
	"strings"
	"unicode"

	"rtk-hackaton/reservation"
)

const (
	maxIdentifierLength = 128
	maxNameLength       = 200
	maxItemsPerList     = 500
	maxQuantity         = 1_000_000
	maxBatchUnits       = 10_000_000
	maxCostPerUnit      = 1_000_000_000
	maxDurationMinutes  = 525_600
	maxPathLength       = 32
)

func validationError(message string) *Error {
	return newError(CodeValidationFailed, message)
}

func validationErrorf(format string, args ...any) *Error {
	return validationError(fmt.Sprintf(format, args...))
}

func validateIdentifier(field, value string) error {
	if value == "" {
		return validationErrorf("%s обязателен", field)
	}
	if len(value) > maxIdentifierLength {
		return validationErrorf("%s длиннее %d символов", field, maxIdentifierLength)
	}
	for _, symbol := range value {
		if unicode.IsSpace(symbol) || unicode.IsControl(symbol) {
			return validationErrorf("%s содержит недопустимые символы", field)
		}
	}
	return nil
}

func validateName(field, value string) error {
	if strings.TrimSpace(value) == "" {
		return validationErrorf("%s обязателен", field)
	}
	if len(value) > maxNameLength {
		return validationErrorf("%s длиннее %d символов", field, maxNameLength)
	}
	return nil
}

func validateItems(field string, items []ItemQuantity) (map[string]int64, error) {
	if len(items) == 0 {
		return nil, validationErrorf("%s не может быть пустым", field)
	}
	if len(items) > maxItemsPerList {
		return nil, validationErrorf("%s содержит больше %d позиций", field, maxItemsPerList)
	}
	quantities := make(map[string]int64, len(items))
	for _, item := range items {
		if err := validateIdentifier(field+".sku", item.SKU); err != nil {
			return nil, err
		}
		if item.Quantity <= 0 || item.Quantity > maxQuantity {
			return nil, validationErrorf("%s.%s должен быть от 1 до %d", field, item.SKU, maxQuantity)
		}
		if _, exists := quantities[item.SKU]; exists {
			return nil, validationErrorf("%s содержит повторяющийся SKU %s", field, item.SKU)
		}
		quantities[item.SKU] = item.Quantity
	}
	return quantities, nil
}

func validateOptionalItems(field string, items []ItemQuantity) (map[string]int64, error) {
	if len(items) == 0 {
		return map[string]int64{}, nil
	}
	return validateItems(field, items)
}

func validateRouteValues(cost, duration int64) error {
	if cost < 0 || cost > maxCostPerUnit {
		return validationError("Стоимость маршрута вне допустимого диапазона")
	}
	if duration <= 0 || duration > maxDurationMinutes {
		return validationError("Время маршрута вне допустимого диапазона")
	}
	return nil
}

func validatePriority(priority int32) error {
	if priority < 1 || priority > reservation.MaxPriority {
		return validationErrorf("priority должен быть от 1 до %d", reservation.MaxPriority)
	}
	return nil
}

func parseVersion(value string) (int64, error) {
	if value == "" {
		return 0, validationError("expectedVersion обязателен")
	}
	parsed, err := strconv.ParseInt(value, 10, 64)
	if err != nil || parsed < 0 {
		return 0, validationError("expectedVersion должен быть неотрицательным целым числом")
	}
	return parsed, nil
}

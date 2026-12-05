package fileformat

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"maps"
	"slices"
	"unicode/utf8"

	"rtk-hackaton/reservation"
)

type input struct {
	Stock    map[string]json.RawMessage `json:"stock"`
	Requests []request                  `json:"requests"`
}

type request struct {
	ID       string                     `json:"id"`
	Priority int                        `json:"priority"`
	Items    map[string]json.RawMessage `json:"items"`
}

type Result struct {
	Requests  []ResultRequest  `json:"requests"`
	FreeStock map[string]int64 `json:"free_stock"`
}

type ResultRequest struct {
	ID        string           `json:"id"`
	Status    string           `json:"status"`
	Shortages map[string]int64 `json:"shortages"`
}

func Parse(raw []byte) (*reservation.Dataset, error) {
	if !utf8.Valid(raw) {
		return nil, errors.New("файл должен быть в UTF-8")
	}
	scanner := json.NewDecoder(bytes.NewReader(raw))
	scanner.UseNumber()
	if err := scanValue(scanner, 0); err != nil {
		var syntax *json.SyntaxError
		if errors.As(err, &syntax) || errors.Is(err, io.EOF) {
			return nil, ValidationError{"Некорректный или неполный JSON", err}
		}
		return nil, err
	}
	if _, err := scanner.Token(); err != io.EOF {
		return nil, errors.New("файл должен содержать один JSON-объект")
	}

	decoder := json.NewDecoder(bytes.NewReader(raw))
	decoder.DisallowUnknownFields()
	var data input
	if err := decoder.Decode(&data); err != nil {
		var mismatch *json.UnmarshalTypeError
		if errors.As(err, &mismatch) && mismatch.Field != "" {
			expected := "подходящее значение"
			switch mismatch.Field {
			case "stock", "requests.items":
				expected = "объект с кодами материалов и количествами"
			case "requests":
				expected = "массив заявок"
			case "requests.id":
				expected = "строка"
			case "requests.priority":
				expected = "целое число"
			}
			return nil, ValidationError{fmt.Sprintf("Поле %s должно содержать %s", mismatch.Field, expected), err}
		}
		return nil, ValidationError{"Ожидался объект со складом и заявками", err}
	}
	if data.Stock == nil || data.Requests == nil {
		return nil, errors.New("поля stock и requests обязательны")
	}

	stock, err := quantities("stock", data.Stock)
	if err != nil {
		return nil, err
	}
	requests := make([]reservation.Request, len(data.Requests))
	for i, entry := range data.Requests {
		items, err := quantities(fmt.Sprintf("requests[%d].items", i), entry.Items)
		if err != nil {
			return nil, err
		}
		requests[i] = reservation.Request{ID: entry.ID, Priority: entry.Priority, Items: items}
	}
	return reservation.New(stock, requests)
}

type ValidationError struct {
	Message string
	Cause   error
}

func (e ValidationError) Error() string { return e.Message }

func quantities(path string, values map[string]json.RawMessage) (map[string]int64, error) {
	result := make(map[string]int64, len(values))
	for _, sku := range slices.Sorted(maps.Keys(values)) {
		var quantity *int64
		if err := json.Unmarshal(values[sku], &quantity); err != nil || quantity == nil {
			return nil, ValidationError{fmt.Sprintf("Количество в %s.%s должно быть целым числом", path, sku), err}
		}
		result[sku] = *quantity
	}
	return result, nil
}

func scanValue(decoder *json.Decoder, depth int) error {
	if depth > 12 {
		return errors.New("превышена глубина JSON")
	}
	token, err := decoder.Token()
	if err != nil {
		return err
	}
	switch token {
	case json.Delim('{'):
		keys := make(map[string]struct{})
		for decoder.More() {
			key, err := decoder.Token()
			if err != nil {
				return err
			}
			name := key.(string)
			if (depth == 0 && name != "stock" && name != "requests") ||
				(depth == 2 && name != "id" && name != "priority" && name != "items") {
				return fmt.Errorf("неизвестное поле %q", name)
			}
			if _, exists := keys[name]; exists {
				return fmt.Errorf("повтор ключа %q", name)
			}
			keys[name] = struct{}{}
			if err := scanValue(decoder, depth+1); err != nil {
				return err
			}
		}
	case json.Delim('['):
		for decoder.More() {
			if err := scanValue(decoder, depth+1); err != nil {
				return err
			}
		}
	default:
		return nil
	}
	_, err = decoder.Token()
	return err
}

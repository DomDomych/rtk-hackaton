package fileformat

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"unicode/utf8"

	"rtk-hackaton/reservation"
)

type input struct {
	Stock    map[string]*int64 `json:"stock"`
	Requests []request         `json:"requests"`
}

type request struct {
	ID       string           `json:"id"`
	Priority int              `json:"priority"`
	Items    map[string]int64 `json:"items"`
}

type Result struct {
	FreeStock map[string]int64 `json:"freeStock"`
	Requests  []ResultRequest  `json:"requests"`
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
		return nil, fmt.Errorf("некорректный JSON: %w", err)
	}
	if _, err := scanner.Token(); err != io.EOF {
		return nil, errors.New("файл должен содержать один JSON-объект")
	}

	decoder := json.NewDecoder(bytes.NewReader(raw))
	decoder.DisallowUnknownFields()
	var data input
	if err := decoder.Decode(&data); err != nil {
		return nil, fmt.Errorf("некорректная схема JSON: %w", err)
	}
	if data.Stock == nil || data.Requests == nil {
		return nil, errors.New("поля stock и requests обязательны")
	}

	stock := make(map[string]int64, len(data.Stock))
	for sku, quantity := range data.Stock {
		if quantity == nil {
			return nil, fmt.Errorf("остаток материала %q должен быть целым числом", sku)
		}
		stock[sku] = *quantity
	}
	requests := make([]reservation.Request, len(data.Requests))
	for i, entry := range data.Requests {
		requests[i] = reservation.Request{ID: entry.ID, Priority: entry.Priority, Items: entry.Items}
	}
	return reservation.New(stock, requests)
}

func Export(dataset *reservation.Dataset) Result {
	result := Result{FreeStock: dataset.Free, Requests: make([]ResultRequest, 0, len(dataset.Requests))}
	for _, entry := range dataset.Requests {
		result.Requests = append(result.Requests, ResultRequest{
			ID: entry.ID, Status: entry.Status, Shortages: dataset.Shortages(entry),
		})
	}
	return result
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

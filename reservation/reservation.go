package reservation

import (
	"errors"
	"fmt"
	"maps"
	"slices"
	"strings"
)

const (
	MaxRequests  = 500
	MaxMaterials = 100
	MaxItems     = 20
	MaxPriority  = 3
	Waiting      = "waiting"
	Reserved     = "reserved"
	Cancelled    = "cancelled"
)

var (
	ErrRequestNotFound = errors.New("request not found")
	ErrNotReserved     = errors.New("request has no active reservation")
)

type Request struct {
	ID       string           `json:"id"`
	Priority int              `json:"priority"`
	Items    map[string]int64 `json:"items"`
}

type Entry struct {
	Request
	Status string `json:"status"`
}

type Dataset struct {
	Stock    map[string]int64 `json:"stock"`
	Free     map[string]int64 `json:"free"`
	Requests []Entry          `json:"requests"`
}

func New(stock map[string]int64, requests []Request) (*Dataset, error) {
	if stock == nil || requests == nil {
		return nil, errors.New("поля stock и requests обязательны")
	}
	if len(requests) > MaxRequests || len(stock) > MaxMaterials {
		return nil, errors.New("превышено допустимое число заявок или материалов")
	}
	materials := make(map[string]struct{}, len(stock))
	for sku, quantity := range stock {
		if !validKey(sku) || quantity < 0 {
			return nil, fmt.Errorf("некорректный остаток материала %q", sku)
		}
		materials[sku] = struct{}{}
	}

	ids := make(map[string]struct{}, len(requests))
	for _, request := range requests {
		if !validKey(request.ID) || request.Priority < 1 || request.Priority > MaxPriority || len(request.Items) == 0 || len(request.Items) > MaxItems {
			return nil, fmt.Errorf("некорректная заявка %q: проверьте id, priority и items", request.ID)
		}
		if _, exists := ids[request.ID]; exists {
			return nil, fmt.Errorf("повтор заявки %q", request.ID)
		}
		ids[request.ID] = struct{}{}
		for sku, quantity := range request.Items {
			if !validKey(sku) || quantity <= 0 {
				return nil, fmt.Errorf("некорректное количество %q в заявке %q", sku, request.ID)
			}
			materials[sku] = struct{}{}
			if len(materials) > MaxMaterials {
				return nil, errors.New("превышено допустимое число материалов")
			}
		}
	}
	return Allocate(stock, requests), nil
}

func Allocate(stock map[string]int64, requests []Request) *Dataset {
	dataset := &Dataset{Stock: maps.Clone(stock), Free: maps.Clone(stock), Requests: make([]Entry, 0, len(requests))}
	for _, request := range requests {
		request.Items = maps.Clone(request.Items)
		dataset.Requests = append(dataset.Requests, Entry{Request: request, Status: Waiting})
	}

	slices.SortFunc(dataset.Requests, func(a, b Entry) int {
		if a.Priority != b.Priority {
			return a.Priority - b.Priority
		}
		return CompareRequestIDs(a.ID, b.ID)
	})
	dataset.allocate()
	return dataset
}

func (d *Dataset) Cancel(id string) error {
	for i := range d.Requests {
		entry := &d.Requests[i]
		if entry.ID != id {
			continue
		}
		if entry.Status != Reserved {
			return ErrNotReserved
		}
		for sku, quantity := range entry.Items {
			d.Free[sku] += quantity
		}
		entry.Status = Cancelled
		d.allocate()
		return nil
	}
	return ErrRequestNotFound
}

func (d *Dataset) Shortages(entry Entry) map[string]int64 {
	shortages := make(map[string]int64)
	if entry.Status == Waiting {
		for sku, quantity := range entry.Items {
			if free := d.Free[sku]; quantity > free {
				shortages[sku] = quantity - free
			}
		}
	}
	return shortages
}

func (d *Dataset) allocate() {
	for i := range d.Requests {
		entry := &d.Requests[i]
		if entry.Status != Waiting || !d.canReserve(entry.Items) {
			continue
		}
		for sku, quantity := range entry.Items {
			d.Free[sku] -= quantity
		}
		entry.Status = Reserved
	}
}

func (d *Dataset) canReserve(items map[string]int64) bool {
	for sku, quantity := range items {
		if d.Free[sku] < quantity {
			return false
		}
	}
	return true
}

func validKey(key string) bool {
	return key != "" && strings.TrimSpace(key) == key && !strings.ContainsRune(key, 0)
}

func CompareRequestIDs(a, b string) int {
	prefixA, numberA := splitID(a)
	prefixB, numberB := splitID(b)
	if order := strings.Compare(prefixA, prefixB); order != 0 {
		return order
	}
	if len(numberA) != len(numberB) {
		return len(numberA) - len(numberB)
	}
	if order := strings.Compare(numberA, numberB); order != 0 {
		return order
	}
	return strings.Compare(a, b)
}

func splitID(id string) (string, string) {
	i := len(id)
	for i > 0 && id[i-1] >= '0' && id[i-1] <= '9' {
		i--
	}
	return id[:i], strings.TrimLeft(id[i:], "0")
}

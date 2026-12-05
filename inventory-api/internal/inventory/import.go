package inventory

import (
	"maps"
	"slices"
	"strings"
)

const maxStockQuantity = 1_000_000_000
const maxImportStock = 10_000
const maxImportRoutes = 10_000

type MultiImportCounts struct {
	Warehouses, Materials, Stock, Requests, Routes int
}

func (c MultiImportCounts) Validate() error {
	for _, list := range []struct {
		name         string
		count, limit int
	}{
		{"warehouses", c.Warehouses, maxItemsPerList},
		{"materials", c.Materials, maxItemsPerList},
		{"stock", c.Stock, maxImportStock},
		{"requests", c.Requests, maxItemsPerList},
		{"routes", c.Routes, maxImportRoutes},
	} {
		if list.count > list.limit {
			return validationErrorf("%s содержит больше %d записей", list.name, list.limit)
		}
	}
	return nil
}

func (s *Service) MultiImport(input Dataset) (StateView, error) {
	counts := MultiImportCounts{
		Warehouses: len(input.Warehouses), Materials: len(input.Materials), Stock: len(input.Stock),
		Requests: len(input.Requests), Routes: len(input.Routes),
	}
	if err := counts.Validate(); err != nil {
		return StateView{}, err
	}
	var view StateView
	_, err := s.write(func(tx *Tx) error {
		dataset, err := buildDataset(input, s.newID(), tx.state.warehouses)
		if err != nil {
			return err
		}
		view, err = tx.mergeDataset(dataset, s.now().UTC())
		return err
	})
	return view, err
}

func buildDataset(input Dataset, id string, existing map[string]Warehouse) (Dataset, error) {
	if len(input.Warehouses) == 0 && len(existing) == 0 {
		return Dataset{}, validationError("warehouses не может быть пустым")
	}
	warehouses := make(map[string]Warehouse, len(input.Warehouses))
	for _, warehouse := range input.Warehouses {
		if err := validateIdentifier("warehouses.id", warehouse.ID); err != nil {
			return Dataset{}, err
		}
		if err := validateName("warehouses.name", warehouse.Name); err != nil {
			return Dataset{}, err
		}
		if _, exists := warehouses[warehouse.ID]; exists {
			return Dataset{}, validationErrorf("Склад %s повторяется", warehouse.ID)
		}
		warehouses[warehouse.ID] = Warehouse{ID: warehouse.ID, Name: strings.TrimSpace(warehouse.Name)}
	}

	materials := make([]Material, 0, len(input.Materials))
	materialCodes := make(map[string]bool, len(input.Materials))
	for _, material := range input.Materials {
		material.Name = strings.TrimSpace(material.Name)
		if err := validateIdentifier("materials.sku", material.SKU); err != nil {
			return Dataset{}, err
		}
		if err := validateName("materials.name", material.Name); err != nil {
			return Dataset{}, err
		}
		if materialCodes[material.SKU] {
			return Dataset{}, validationError("Код материала повторяется в реестре")
		}
		materialCodes[material.SKU] = true
		materials = append(materials, material)
	}
	stock := make([]StockItem, 0, len(input.Stock))
	warehouseExists := func(id string) bool {
		_, incoming := warehouses[id]
		_, known := existing[id]
		return incoming || known
	}
	stockKeys := make(map[stockKey]bool, len(input.Stock))
	for _, item := range input.Stock {
		if !warehouseExists(item.WarehouseID) {
			return Dataset{}, validationErrorf("Склад %s из stock не найден", item.WarehouseID)
		}
		if err := validateIdentifier("stock.sku", item.SKU); err != nil {
			return Dataset{}, err
		}
		if item.OnHand < 0 || item.OnHand > maxStockQuantity {
			return Dataset{}, validationErrorf("stock.%s вне допустимого диапазона", item.SKU)
		}
		if item.Reserved != 0 || item.Held != 0 {
			return Dataset{}, validationError("stock.reserved и stock.held задаются сервисом")
		}
		key := stockKey{WarehouseID: item.WarehouseID, SKU: item.SKU}
		if stockKeys[key] {
			return Dataset{}, validationErrorf("Остаток %s на складе %s повторяется", item.SKU, item.WarehouseID)
		}
		stockKeys[key] = true
		stock = append(stock, StockItem{WarehouseID: item.WarehouseID, SKU: item.SKU, OnHand: item.OnHand})
	}

	requests := make([]Request, 0, len(input.Requests))
	requestIDs := make(map[string]bool, len(input.Requests))
	for _, request := range input.Requests {
		if err := validateIdentifier("requests.id", request.ID); err != nil {
			return Dataset{}, err
		}
		if requestIDs[request.ID] {
			return Dataset{}, validationErrorf("Заявка %s повторяется", request.ID)
		}
		requestIDs[request.ID] = true
		if !warehouseExists(request.WarehouseID) {
			return Dataset{}, validationErrorf("Склад %s заявки %s не найден", request.WarehouseID, request.ID)
		}
		if err := validatePriority(request.Priority); err != nil {
			return Dataset{}, err
		}
		if _, err := validateItems("requests.items", request.Items); err != nil {
			return Dataset{}, err
		}
		requests = append(requests, Request{
			ID:          request.ID,
			CreatedAt:   request.CreatedAt.UTC(),
			WarehouseID: request.WarehouseID,
			Priority:    request.Priority,
			Status:      StatusWaiting,
			Items:       cloneItems(request.Items),
		})
	}

	routes := make([]Route, 0, len(input.Routes))
	routeKeys := make(map[routeKey]bool, len(input.Routes))
	for _, route := range input.Routes {
		if !warehouseExists(route.FromWarehouseID) {
			return Dataset{}, validationErrorf("Склад %s маршрута не найден", route.FromWarehouseID)
		}
		if !warehouseExists(route.ToWarehouseID) {
			return Dataset{}, validationErrorf("Склад %s маршрута не найден", route.ToWarehouseID)
		}
		if route.FromWarehouseID == route.ToWarehouseID {
			return Dataset{}, validationError("Маршрут не может вести на тот же склад")
		}
		if err := validateRouteValues(route.CostPerUnitKopecks, route.DurationMinutes); err != nil {
			return Dataset{}, err
		}
		key := routeKey{FromWarehouseID: route.FromWarehouseID, ToWarehouseID: route.ToWarehouseID}
		if routeKeys[key] {
			return Dataset{}, validationErrorf("Маршрут %s → %s повторяется", route.FromWarehouseID, route.ToWarehouseID)
		}
		routeKeys[key] = true
		routes = append(routes, route)
	}

	return Dataset{
		ID:         id,
		Materials:  materials,
		Mode:       ModeMulti,
		Warehouses: mapWarehouses(warehouses),
		Stock:      stock,
		Requests:   requests,
		Routes:     routes,
	}, nil
}

func mapWarehouses(warehouses map[string]Warehouse) []Warehouse {
	values := make([]Warehouse, 0, len(warehouses))
	for _, id := range slices.Sorted(maps.Keys(warehouses)) {
		values = append(values, warehouses[id])
	}
	return values
}

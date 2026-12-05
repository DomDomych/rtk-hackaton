package inventory

import (
	"math"
	"sort"
	"strconv"
	"sync"

	"rtk-hackaton/reservation"
)

type Store struct {
	mu      sync.Mutex
	state   *storeState
	backend Persistence
}

type storeState struct {
	materials     map[string]Material
	datasetID     string
	version       int64
	mode          string
	warehouses    map[string]Warehouse
	stock         map[stockKey]StockItem
	routes        map[routeKey]Route
	requests      map[string]Request
	shipments     map[string]Shipment
	shipmentOrder []string
	planShipments map[string][]string
	holds         map[holdKey]int64
}

type stockKey struct {
	WarehouseID string
	SKU         string
}

type routeKey struct {
	FromWarehouseID string
	ToWarehouseID   string
}

type holdKey struct {
	RequestID string
	SKU       string
}

type Tx struct {
	state *storeState
	undo  []func()
}

func NewStore() *Store {
	return &Store{state: &storeState{
		materials:     make(map[string]Material),
		version:       0,
		mode:          ModeMulti,
		warehouses:    make(map[string]Warehouse),
		stock:         make(map[stockKey]StockItem),
		routes:        make(map[routeKey]Route),
		requests:      make(map[string]Request),
		shipments:     make(map[string]Shipment),
		planShipments: make(map[string][]string),
		holds:         make(map[holdKey]int64),
	}}
}

func (s *Store) Read(fn func(*Tx) error) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	return fn(&Tx{state: s.state})
}

func (s *Store) Write(fn func(*Tx) error) (string, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	tx := &Tx{state: s.state}
	if err := fn(tx); err != nil {
		for index := len(tx.undo) - 1; index >= 0; index-- {
			tx.undo[index]()
		}
		return tx.Version(), err
	}
	return tx.Version(), nil
}

func (tx *Tx) recordUndo(undo func()) {
	tx.undo = append(tx.undo, undo)
}

func (tx *Tx) DatasetID() string {
	return tx.state.datasetID
}

func (tx *Tx) SetDatasetID(id string) {
	previous := tx.state.datasetID
	tx.recordUndo(func() { tx.state.datasetID = previous })
	tx.state.datasetID = id
}

func (tx *Tx) Version() string {
	return strconv.FormatInt(tx.state.version, 10)
}

func (tx *Tx) Mode() string {
	return tx.state.mode
}

func (tx *Tx) BumpVersion() {
	previous := tx.state.version
	tx.recordUndo(func() {
		tx.state.version = previous
	})
	tx.state.version++
}

func (tx *Tx) Warehouse(id string) (Warehouse, bool) {
	warehouse, ok := tx.state.warehouses[id]
	return warehouse, ok
}

func (tx *Tx) Warehouses() []Warehouse {
	warehouses := make([]Warehouse, 0, len(tx.state.warehouses))
	for _, warehouse := range tx.state.warehouses {
		warehouses = append(warehouses, warehouse)
	}
	sort.Slice(warehouses, func(left, right int) bool {
		return warehouses[left].ID < warehouses[right].ID
	})
	return warehouses
}

func (tx *Tx) PutWarehouse(warehouse Warehouse) {
	previous, existed := tx.state.warehouses[warehouse.ID]
	tx.recordUndo(func() {
		if existed {
			tx.state.warehouses[warehouse.ID] = previous
			return
		}
		delete(tx.state.warehouses, warehouse.ID)
	})
	tx.state.warehouses[warehouse.ID] = warehouse
}

func (tx *Tx) Stock(warehouseID, sku string) StockItem {
	item, ok := tx.state.stock[stockKey{WarehouseID: warehouseID, SKU: sku}]
	if !ok {
		return StockItem{WarehouseID: warehouseID, SKU: sku}
	}
	return item
}

func (tx *Tx) SetStock(item StockItem) {
	key := stockKey{WarehouseID: item.WarehouseID, SKU: item.SKU}
	previous, existed := tx.state.stock[key]
	tx.recordUndo(func() {
		if existed {
			tx.state.stock[key] = previous
			return
		}
		delete(tx.state.stock, key)
	})
	tx.state.stock[key] = item
}

func (tx *Tx) DeleteStock(warehouseID, sku string) {
	key := stockKey{WarehouseID: warehouseID, SKU: sku}
	previous, exists := tx.state.stock[key]
	if !exists {
		return
	}
	tx.recordUndo(func() { tx.state.stock[key] = previous })
	delete(tx.state.stock, key)
}

func (tx *Tx) AddOnHand(warehouseID, sku string, quantity int64) error {
	item := tx.Stock(warehouseID, sku)
	if quantity < 0 || item.OnHand < 0 || quantity > math.MaxInt64-item.OnHand {
		return validationError("Итоговый остаток выходит за допустимый диапазон")
	}
	item.OnHand += quantity
	tx.SetStock(item)
	return nil
}

func (tx *Tx) AddReserved(warehouseID, sku string, quantity int64) {
	item := tx.Stock(warehouseID, sku)
	item.Reserved += quantity
	tx.SetStock(item)
}

func (tx *Tx) StockItems() []StockItem {
	items := make([]StockItem, 0, len(tx.state.stock))
	for _, item := range tx.state.stock {
		items = append(items, item)
	}
	sort.Slice(items, func(left, right int) bool {
		if items[left].WarehouseID != items[right].WarehouseID {
			return items[left].WarehouseID < items[right].WarehouseID
		}
		return items[left].SKU < items[right].SKU
	})
	return items
}

func (tx *Tx) Route(from, to string) (Route, bool) {
	route, ok := tx.state.routes[routeKey{FromWarehouseID: from, ToWarehouseID: to}]
	return route, ok
}

func (tx *Tx) Routes() []Route {
	routes := make([]Route, 0, len(tx.state.routes))
	for _, route := range tx.state.routes {
		routes = append(routes, route)
	}
	sort.Slice(routes, func(left, right int) bool {
		if routes[left].FromWarehouseID != routes[right].FromWarehouseID {
			return routes[left].FromWarehouseID < routes[right].FromWarehouseID
		}
		return routes[left].ToWarehouseID < routes[right].ToWarehouseID
	})
	return routes
}

func (tx *Tx) PutRoute(route Route) {
	key := routeKey{FromWarehouseID: route.FromWarehouseID, ToWarehouseID: route.ToWarehouseID}
	previous, existed := tx.state.routes[key]
	tx.recordUndo(func() {
		if existed {
			tx.state.routes[key] = previous
			return
		}
		delete(tx.state.routes, key)
	})
	tx.state.routes[key] = route
}

func (tx *Tx) DeleteRoute(from, to string) bool {
	key := routeKey{FromWarehouseID: from, ToWarehouseID: to}
	previous, found := tx.state.routes[key]
	if !found {
		return false
	}
	tx.recordUndo(func() { tx.state.routes[key] = previous })
	delete(tx.state.routes, key)
	return true
}

func (tx *Tx) Request(id string) (Request, bool) {
	request, ok := tx.state.requests[id]
	if !ok {
		return Request{}, false
	}
	request.Items = cloneItems(request.Items)
	return request, true
}

func (tx *Tx) Requests() []Request {
	requests := make([]Request, 0, len(tx.state.requests))
	for _, request := range tx.state.requests {
		requests = append(requests, request)
	}
	sort.Slice(requests, func(left, right int) bool {
		if requests[left].Priority != requests[right].Priority {
			return requests[left].Priority < requests[right].Priority
		}
		return reservation.CompareRequestIDs(requests[left].ID, requests[right].ID) < 0
	})
	return requests
}

func (tx *Tx) WaitingRequests() []Request {
	waiting := make([]Request, 0, len(tx.state.requests))
	for _, request := range tx.Requests() {
		if request.Status == StatusWaiting {
			waiting = append(waiting, request)
		}
	}
	return waiting
}

func (tx *Tx) SetRequest(request Request) {
	previous, existed := tx.state.requests[request.ID]
	request.Items = cloneItems(request.Items)
	tx.recordUndo(func() {
		if existed {
			tx.state.requests[request.ID] = previous
			return
		}
		delete(tx.state.requests, request.ID)
	})
	tx.state.requests[request.ID] = request
}

func (tx *Tx) SetRequestStatus(id string, status RequestStatus) {
	request, ok := tx.Request(id)
	if !ok {
		return
	}
	request.Status = status
	tx.SetRequest(request)
}

func (tx *Tx) Shipment(id string) (Shipment, bool) {
	shipment, ok := tx.state.shipments[id]
	if !ok {
		return Shipment{}, false
	}
	shipment.Items = cloneItems(shipment.Items)
	shipment.PathWarehouseIDs = cloneStrings(shipment.PathWarehouseIDs)
	return shipment, true
}

func (tx *Tx) Shipments() []Shipment {
	shipments := make([]Shipment, 0, len(tx.state.shipmentOrder))
	for _, id := range tx.state.shipmentOrder {
		shipment, ok := tx.Shipment(id)
		if ok {
			shipments = append(shipments, shipment)
		}
	}
	return shipments
}

func (tx *Tx) ShipmentsByIDs(ids []string) []Shipment {
	shipments := make([]Shipment, 0, len(ids))
	for _, id := range ids {
		shipment, ok := tx.Shipment(id)
		if ok {
			shipments = append(shipments, shipment)
		}
	}
	return shipments
}

func (tx *Tx) AddShipment(shipment Shipment) {
	stored := shipment
	stored.Items = cloneItems(shipment.Items)
	stored.PathWarehouseIDs = cloneStrings(shipment.PathWarehouseIDs)
	tx.recordUndo(func() {
		delete(tx.state.shipments, stored.ID)
		order := make([]string, 0, len(tx.state.shipmentOrder))
		for _, id := range tx.state.shipmentOrder {
			if id != stored.ID {
				order = append(order, id)
			}
		}
		tx.state.shipmentOrder = order
	})
	tx.state.shipments[stored.ID] = stored
	tx.state.shipmentOrder = append(tx.state.shipmentOrder, stored.ID)
}

func (tx *Tx) SetShipmentStatus(id string, status ShipmentStatus) {
	shipment, ok := tx.Shipment(id)
	if !ok {
		return
	}
	previous := tx.state.shipments[id]
	tx.recordUndo(func() {
		tx.state.shipments[id] = previous
	})
	shipment.Status = status
	tx.state.shipments[id] = shipment
}

func (tx *Tx) PlanShipmentIDs(planID string) ([]string, bool) {
	ids, ok := tx.state.planShipments[planID]
	if !ok {
		return nil, false
	}
	return cloneStrings(ids), true
}

func (tx *Tx) AddPlanShipments(planID string, ids []string) {
	previous, existed := tx.state.planShipments[planID]
	tx.recordUndo(func() {
		if existed {
			tx.state.planShipments[planID] = previous
			return
		}
		delete(tx.state.planShipments, planID)
	})
	tx.state.planShipments[planID] = cloneStrings(ids)
}

func (tx *Tx) Holds(requestID string) map[string]int64 {
	held := make(map[string]int64)
	for key, quantity := range tx.state.holds {
		if key.RequestID == requestID {
			held[key.SKU] = quantity
		}
	}
	return held
}

func (tx *Tx) AddHold(requestID, warehouseID, sku string, quantity int64) {
	if quantity <= 0 {
		return
	}
	key := holdKey{RequestID: requestID, SKU: sku}
	previous, existed := tx.state.holds[key]
	tx.recordUndo(func() {
		if existed {
			tx.state.holds[key] = previous
			return
		}
		delete(tx.state.holds, key)
	})
	tx.state.holds[key] = previous + quantity
	item := tx.Stock(warehouseID, sku)
	item.Held += quantity
	tx.SetStock(item)
}

func (tx *Tx) ReleaseHold(requestID, warehouseID, sku string, quantity int64) {
	tx.releaseHold(holdKey{RequestID: requestID, SKU: sku}, warehouseID, quantity)
}

func (tx *Tx) ReleaseHolds(requestID string) {
	request, ok := tx.Request(requestID)
	if !ok {
		return
	}
	keys := make([]holdKey, 0, len(tx.state.holds))
	for key := range tx.state.holds {
		if key.RequestID == requestID {
			keys = append(keys, key)
		}
	}
	for _, key := range keys {
		tx.releaseHold(key, request.WarehouseID, tx.state.holds[key])
	}
}

func (tx *Tx) releaseHold(key holdKey, warehouseID string, quantity int64) {
	current, existed := tx.state.holds[key]
	if !existed || current <= 0 {
		return
	}
	if quantity <= 0 {
		return
	}
	if quantity > current {
		quantity = current
	}
	previous := current
	tx.recordUndo(func() {
		tx.state.holds[key] = previous
	})
	if current == quantity {
		delete(tx.state.holds, key)
	} else {
		tx.state.holds[key] = current - quantity
	}
	item := tx.Stock(warehouseID, key.SKU)
	item.Held -= quantity
	if item.Held < 0 {
		item.Held = 0
	}
	tx.SetStock(item)
}

func (tx *Tx) FilterShipments(status string, warehouseID string) []Shipment {
	shipments := make([]Shipment, 0)
	for _, shipment := range tx.Shipments() {
		if status != "" && string(shipment.Status) != status {
			continue
		}
		if warehouseID != "" && !shipmentTouchesWarehouse(shipment, warehouseID) {
			continue
		}
		shipments = append(shipments, shipment)
	}
	return shipments
}

func (tx *Tx) InTransitShipments() []Shipment {
	shipments := make([]Shipment, 0)
	for _, shipment := range tx.Shipments() {
		if shipment.Status == ShipmentInTransit {
			shipments = append(shipments, shipment)
		}
	}
	return shipments
}

func (tx *Tx) ReplaceDataset(dataset Dataset) {
	previous := *tx.state
	tx.recordUndo(func() {
		*tx.state = previous
	})
	tx.state.datasetID = dataset.ID
	tx.state.version++
	tx.state.mode = dataset.Mode
	tx.state.warehouses = make(map[string]Warehouse, len(dataset.Warehouses))
	for _, warehouse := range dataset.Warehouses {
		tx.state.warehouses[warehouse.ID] = warehouse
	}
	tx.state.stock = make(map[stockKey]StockItem, len(dataset.Stock))
	for _, item := range dataset.Stock {
		tx.state.stock[stockKey{WarehouseID: item.WarehouseID, SKU: item.SKU}] = item
	}
	tx.state.routes = make(map[routeKey]Route, len(dataset.Routes))
	for _, route := range dataset.Routes {
		tx.state.routes[routeKey{FromWarehouseID: route.FromWarehouseID, ToWarehouseID: route.ToWarehouseID}] = route
	}
	tx.state.requests = make(map[string]Request, len(dataset.Requests))
	for _, request := range dataset.Requests {
		request.Items = cloneItems(request.Items)
		tx.state.requests[request.ID] = request
	}
	tx.state.holds = make(map[holdKey]int64)
}

func shipmentTouchesWarehouse(shipment Shipment, warehouseID string) bool {
	if shipment.FromWarehouseID == warehouseID || shipment.ToWarehouseID == warehouseID {
		return true
	}
	for _, id := range shipment.PathWarehouseIDs {
		if id == warehouseID {
			return true
		}
	}
	return false
}

package inventory

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"strconv"
	"strings"
	"time"
)

type Service struct {
	ctx   context.Context
	store *Store
	now   func() time.Time
	newID func() string
}

func NewService(store *Store) *Service {
	return &Service{ctx: context.Background(), store: store, now: time.Now, newID: randomID}
}

func (s *Service) WithContext(ctx context.Context) *Service {
	scoped := *s
	scoped.ctx = ctx
	return &scoped
}

func (s *Service) read(fn func(*Tx) error) error {
	return s.store.read(s.ctx, fn)
}

func (s *Service) write(fn func(*Tx) error) (string, error) {
	return s.store.write(s.ctx, fn)
}

func randomID() string {
	var buffer [8]byte
	if _, err := rand.Read(buffer[:]); err != nil {
		return strconv.FormatInt(time.Now().UnixNano(), 16)
	}
	return hex.EncodeToString(buffer[:])
}

func (s *Service) StateView() (StateView, error) {
	var view StateView
	err := s.read(func(tx *Tx) error {
		view = tx.StateView()
		return nil
	})
	return view, err
}

func (s *Service) Warehouses() ([]Warehouse, error) {
	var warehouses []Warehouse
	err := s.read(func(tx *Tx) error {
		warehouses = tx.Warehouses()
		return nil
	})
	return warehouses, err
}

func (s *Service) CreateWarehouse(id, name, expectedVersion string) (Warehouse, string, error) {
	var warehouse Warehouse
	version, err := s.write(func(tx *Tx) error {
		if err := tx.checkVersion(expectedVersion); err != nil {
			return err
		}
		if id == "" {
			id = "WH-" + s.newID()
		}
		if err := validateIdentifier("id", id); err != nil {
			return err
		}
		if err := validateName("name", name); err != nil {
			return err
		}
		for _, existing := range tx.state.warehouses {
			if strings.EqualFold(existing.Name, strings.TrimSpace(name)) {
				return newError(CodeWarehouseExists, "Склад с таким названием уже существует")
			}
		}
		if _, exists := tx.Warehouse(id); exists {
			return newError(CodeWarehouseExists, "Склад с таким идентификатором уже существует")
		}
		if tx.DatasetID() == "" {
			tx.SetDatasetID(s.newID())
		}
		tx.BumpVersion()
		warehouse = Warehouse{ID: id, Name: strings.TrimSpace(name)}
		if id != DefaultWarehouse {
			tx.setMode(ModeMulti)
		}
		tx.PutWarehouse(warehouse)
		return nil
	})
	return warehouse, version, err
}

func (s *Service) Routes() ([]Route, error) {
	var routes []Route
	err := s.read(func(tx *Tx) error {
		routes = tx.Routes()
		return nil
	})
	return routes, err
}

func (s *Service) PutRoute(route Route, expectedVersion string) (Route, string, error) {
	return s.saveRoute(route, expectedVersion, nil, false)
}

func (s *Service) CreateRoute(route Route, expectedVersion string) (Route, string, error) {
	return s.saveRoute(route, expectedVersion, nil, true)
}

func (s *Service) EditRoute(from, to string, route Route, expectedVersion string) (Route, string, error) {
	return s.saveRoute(route, expectedVersion, &routeKey{FromWarehouseID: from, ToWarehouseID: to}, false)
}

func (s *Service) saveRoute(route Route, expectedVersion string, original *routeKey, createOnly bool) (Route, string, error) {
	version, err := s.write(func(tx *Tx) error {
		if err := tx.checkVersion(expectedVersion); err != nil {
			return err
		}
		if err := validateIdentifier("fromId", route.FromWarehouseID); err != nil {
			return err
		}
		if err := validateIdentifier("toId", route.ToWarehouseID); err != nil {
			return err
		}
		if route.FromWarehouseID == route.ToWarehouseID {
			return validationError("Маршрут не может вести на тот же склад")
		}
		if _, ok := tx.Warehouse(route.FromWarehouseID); !ok {
			return newError(CodeWarehouseNotFound, "Склад отправления не найден")
		}
		if _, ok := tx.Warehouse(route.ToWarehouseID); !ok {
			return newError(CodeWarehouseNotFound, "Склад назначения не найден")
		}
		if err := validateRouteValues(route.CostPerUnitKopecks, route.DurationMinutes); err != nil {
			return err
		}
		if createOnly {
			if _, exists := tx.Route(route.FromWarehouseID, route.ToWarehouseID); exists {
				return newError(CodeRouteExists, "Маршрут между этими складами уже существует")
			}
		}
		if original != nil {
			if _, exists := tx.Route(original.FromWarehouseID, original.ToWarehouseID); !exists {
				return newError(CodeRouteNotFound, "Маршрут не найден")
			}
			if *original != (routeKey{FromWarehouseID: route.FromWarehouseID, ToWarehouseID: route.ToWarehouseID}) {
				if _, exists := tx.Route(route.FromWarehouseID, route.ToWarehouseID); exists {
					return newError(CodeRouteExists, "Маршрут между этими складами уже существует")
				}
				tx.DeleteRoute(original.FromWarehouseID, original.ToWarehouseID)
			}
		}
		tx.BumpVersion()
		tx.PutRoute(route)
		return nil
	})
	return route, version, err
}

func (s *Service) ReceiveStock(warehouseID string, items []ItemQuantity, expectedVersion string) (StateView, error) {
	var view StateView
	_, err := s.write(func(tx *Tx) error {
		if err := tx.checkVersion(expectedVersion); err != nil {
			return err
		}
		if _, ok := tx.Warehouse(warehouseID); !ok {
			return newError(CodeWarehouseNotFound, "Склад не найден")
		}
		if _, err := validateItems("items", items); err != nil {
			return err
		}
		tx.BumpVersion()
		for _, item := range items {
			if err := tx.requireMaterial(item.SKU); err != nil {
				return err
			}
			if err := tx.AddOnHand(warehouseID, item.SKU, item.Quantity); err != nil {
				return err
			}
		}
		tx.allocate()
		view = tx.StateView()
		return nil
	})
	return view, err
}

func (s *Service) DeleteRoute(from, to, expectedVersion string) (string, error) {
	return s.write(func(tx *Tx) error {
		if err := tx.checkVersion(expectedVersion); err != nil {
			return err
		}
		if !tx.DeleteRoute(from, to) {
			return newError(CodeRouteNotFound, "Маршрут не найден")
		}
		tx.BumpVersion()
		return nil
	})
}

func (s *Service) Shipments(status, warehouseID string) ([]Shipment, error) {
	if status != "" && status != string(ShipmentInTransit) && status != string(ShipmentReceived) {
		return nil, validationError("status должен быть in_transit или received")
	}
	var shipments []Shipment
	err := s.read(func(tx *Tx) error {
		shipments = tx.FilterShipments(status, warehouseID)
		return nil
	})
	return shipments, err
}

func (s *Service) ReceiveShipment(shipmentID string) (Shipment, string, error) {
	var shipment Shipment
	version, err := s.write(func(tx *Tx) error {
		current, ok := tx.Shipment(shipmentID)
		if !ok {
			return newError(CodeShipmentNotFound, "Перевозка не найдена")
		}
		shipment = current
		if current.Status == ShipmentReceived {
			return nil
		}
		if current.Status != ShipmentInTransit {
			return newError(CodeConflict, "Перевозка находится в недопустимом статусе")
		}
		if _, ok := tx.Warehouse(current.ToWarehouseID); !ok {
			return newError(CodeWarehouseNotFound, "Склад назначения не найден")
		}
		tx.BumpVersion()
		for _, item := range current.Items {
			if err := tx.AddOnHand(current.ToWarehouseID, item.SKU, item.Quantity); err != nil {
				return err
			}
		}
		if request, ok := tx.Request(current.RequestID); ok && request.Status == StatusWaitingDelivery {
			for _, item := range current.Items {
				tx.AddHold(request.ID, request.WarehouseID, item.SKU, item.Quantity)
			}
			if holdsCover(tx, request) {
				reserveFromHolds(tx, request)
			}
		}
		tx.SetShipmentStatus(current.ID, ShipmentReceived)
		tx.allocate()
		shipment, _ = tx.Shipment(current.ID)
		return nil
	})
	return shipment, version, err
}

func (s *Service) CancelRequest(requestID, expectedVersion string) (StateView, error) {
	var view StateView
	_, err := s.write(func(tx *Tx) error {
		request, ok := tx.Request(requestID)
		if !ok {
			return newError(CodeRequestNotFound, "Заявка не найдена")
		}
		if err := tx.checkVersion(expectedVersion); err != nil {
			return err
		}
		switch request.Status {
		case StatusCancelled:
			view = tx.StateView()
			return nil
		case StatusWaiting, StatusWaitingDelivery, StatusReserved:
		default:
			return newError(CodeRequestNotCancellable, "Заявку нельзя отменить в текущем статусе")
		}
		tx.BumpVersion()
		tx.ReleaseHolds(request.ID)
		if request.Status == StatusReserved {
			for _, item := range request.Items {
				tx.AddReserved(request.WarehouseID, item.SKU, -item.Quantity)
			}
		}
		tx.SetRequestStatus(request.ID, StatusCancelled)
		tx.allocate()
		view = tx.StateView()
		return nil
	})
	return view, err
}

func (s *Service) Snapshot(datasetID, requestID string) (Snapshot, error) {
	var snapshot Snapshot
	err := s.read(func(tx *Tx) error {
		if datasetID != tx.DatasetID() {
			return newError(CodeStalePlan, "Набор данных устарел")
		}
		request, ok := tx.Request(requestID)
		if !ok {
			return newError(CodeRequestNotFound, "Заявка не найдена")
		}
		if request.Status != StatusWaiting {
			return newError(CodeRequestNotWaiting, "Заявка не ожидает расчёта")
		}
		snapshot = tx.Snapshot(requestID)
		return nil
	})
	return snapshot, err
}

func (tx *Tx) checkVersion(expected string) error {
	parsed, err := parseVersion(expected)
	if err != nil {
		return err
	}
	current, _ := strconv.ParseInt(tx.Version(), 10, 64)
	if parsed != current {
		return newError(CodeStaleVersion, "Версия состояния устарела")
	}
	return nil
}

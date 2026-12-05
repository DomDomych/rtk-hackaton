package inventory

import (
	"fmt"
	"strconv"
	"time"
)

type preparedTransfer struct {
	from     string
	to       string
	path     []string
	items    []ItemQuantity
	cost     int64
	duration int64
}

func (s *Service) Dispatch(plan DispatchPlan) (DispatchResult, error) {
	var result DispatchResult
	now := s.now().UTC()
	version, err := s.store.Write(func(tx *Tx) error {
		if err := validateIdentifier("planId", plan.PlanID); err != nil {
			return err
		}
		if ids, ok := tx.PlanShipmentIDs(plan.PlanID); ok {
			result.Shipments = tx.ShipmentsByIDs(ids)
			return nil
		}
		if plan.DatasetID != tx.DatasetID() {
			return newError(CodeStalePlan, "План устарел")
		}
		requestedVersion, err := strconv.ParseInt(plan.Version, 10, 64)
		if err != nil || requestedVersion < 0 {
			return newError(CodeInvalidPlan, "Версия плана некорректна")
		}
		currentVersion, _ := strconv.ParseInt(tx.Version(), 10, 64)
		if requestedVersion != currentVersion {
			return newError(CodeStalePlan, "План устарел")
		}
		if plan.ExpiresAt.IsZero() || !now.Before(plan.ExpiresAt.UTC()) {
			return newError(CodePlanExpired, "Предпросмотр плана истёк")
		}
		request, ok := tx.Request(plan.RequestID)
		if !ok {
			return newError(CodeRequestNotFound, "Заявка не найдена")
		}
		if request.Status != StatusWaiting {
			return newError(CodeRequestNotWaiting, "Заявка не ожидает перевозки")
		}
		transfers, local, err := prepareDispatch(tx, request, plan)
		if err != nil {
			return err
		}
		if err := checkDispatchFree(tx, request, local, transfers); err != nil {
			return err
		}
		tx.BumpVersion()
		result.Shipments = applyDispatch(tx, request, local, transfers, plan.PlanID, now)
		return nil
	})
	result.Version = version
	return result, err
}

func (s *Service) DispatchByPlanID(planID string) (DispatchResult, error) {
	var result DispatchResult
	err := s.store.Read(func(tx *Tx) error {
		ids, ok := tx.PlanShipmentIDs(planID)
		if !ok {
			return newError(CodeNotFound, "План не отправлен")
		}
		result.Shipments = tx.ShipmentsByIDs(ids)
		result.Version = tx.Version()
		return nil
	})
	return result, err
}

func prepareDispatch(tx *Tx, request Request, plan DispatchPlan) ([]preparedTransfer, map[string]int64, error) {
	needed, err := validateItems("request.items", request.Items)
	if err != nil {
		return nil, nil, err
	}
	local, err := validateOptionalItems("localHolds", plan.LocalHolds)
	if err != nil {
		return nil, nil, err
	}
	for sku := range local {
		if _, ok := needed[sku]; !ok {
			return nil, nil, newError(CodeInvalidPlan, "Удержание содержит материал вне комплекта заявки")
		}
	}
	transfers := make([]preparedTransfer, 0, len(plan.Transfers))
	delivered := make(map[string]int64, len(needed))
	for _, transfer := range plan.Transfers {
		prepared, err := prepareTransfer(tx, request, transfer)
		if err != nil {
			return nil, nil, err
		}
		for _, item := range prepared.items {
			delivered[item.SKU] += item.Quantity
		}
		transfers = append(transfers, prepared)
	}
	for sku, quantity := range needed {
		if local[sku]+delivered[sku] != quantity {
			return nil, nil, newError(CodeInvalidPlan, "План не покрывает полный комплект заявки")
		}
	}
	for sku := range delivered {
		if _, ok := needed[sku]; !ok {
			return nil, nil, newError(CodeInvalidPlan, "Перевозка содержит материал вне комплекта заявки")
		}
	}
	return transfers, local, nil
}

func prepareTransfer(tx *Tx, request Request, transfer Transfer) (preparedTransfer, error) {
	quantities, err := validateItems("transfer.items", transfer.Items)
	if err != nil {
		return preparedTransfer{}, err
	}
	if transfer.FromWarehouseID == "" || transfer.FromWarehouseID == request.WarehouseID {
		return preparedTransfer{}, newError(CodeInvalidPlan, "Донор перевозки указан неверно")
	}
	if transfer.ToWarehouseID != request.WarehouseID {
		return preparedTransfer{}, newError(CodeInvalidPlan, "Перевозка ведёт не на склад заявки")
	}
	if _, ok := tx.Warehouse(transfer.FromWarehouseID); !ok {
		return preparedTransfer{}, newError(CodeInvalidPlan, "Донор перевозки не найден")
	}
	path, err := normalizePath(tx, transfer.FromWarehouseID, transfer.ToWarehouseID, transfer.PathWarehouseIDs)
	if err != nil {
		return preparedTransfer{}, err
	}
	units := int64(0)
	for _, quantity := range quantities {
		units += quantity
	}
	if units > maxBatchUnits {
		return preparedTransfer{}, newError(CodeInvalidPlan, "Партия перевозки слишком велика")
	}
	cost, duration, err := pathCost(tx, path, units)
	if err != nil {
		return preparedTransfer{}, err
	}
	if cost != transfer.CostKopecks || duration != transfer.DurationMinutes {
		return preparedTransfer{}, newError(CodeStalePlan, "План устарел")
	}
	return preparedTransfer{
		from:     transfer.FromWarehouseID,
		to:       transfer.ToWarehouseID,
		path:     path,
		items:    cloneItems(transfer.Items),
		cost:     cost,
		duration: duration,
	}, nil
}

func normalizePath(tx *Tx, from, to string, path []string) ([]string, error) {
	normalized := cloneStrings(path)
	if len(normalized) == 0 {
		normalized = []string{from, to}
	}
	if normalized[0] != from {
		normalized = append([]string{from}, normalized...)
	}
	if normalized[len(normalized)-1] != to {
		normalized = append(normalized, to)
	}
	if len(normalized) < 2 || len(normalized) > maxPathLength+1 {
		return nil, newError(CodeInvalidPlan, "Некорректный маршрут перевозки")
	}
	seen := make(map[string]bool, len(normalized))
	for _, id := range normalized {
		if seen[id] {
			return nil, newError(CodeInvalidPlan, "Маршрут содержит повторяющийся склад")
		}
		seen[id] = true
		if _, ok := tx.Warehouse(id); !ok {
			return nil, newError(CodeInvalidPlan, "Маршрут содержит неизвестный склад")
		}
	}
	return normalized, nil
}

func pathCost(tx *Tx, path []string, units int64) (int64, int64, error) {
	var cost, duration int64
	for index := 0; index+1 < len(path); index++ {
		route, ok := tx.Route(path[index], path[index+1])
		if !ok {
			return 0, 0, newError(CodeStalePlan, "Маршрут перевозки недоступен")
		}
		cost += route.CostPerUnitKopecks * units
		duration += route.DurationMinutes
	}
	return cost, duration, nil
}

func checkDispatchFree(tx *Tx, request Request, local map[string]int64, transfers []preparedTransfer) error {
	for sku, quantity := range local {
		if tx.Stock(request.WarehouseID, sku).Free() < quantity {
			return newError(CodeStalePlan, "План устарел")
		}
	}
	demand := make(map[stockKey]int64)
	for _, transfer := range transfers {
		for _, item := range transfer.items {
			demand[stockKey{WarehouseID: transfer.from, SKU: item.SKU}] += item.Quantity
		}
	}
	for key, quantity := range demand {
		if tx.Stock(key.WarehouseID, key.SKU).Free() < quantity {
			return newError(CodeStalePlan, "План устарел")
		}
	}
	return nil
}

func applyDispatch(tx *Tx, request Request, local map[string]int64, transfers []preparedTransfer, planID string, now time.Time) []Shipment {
	shipments := make([]Shipment, 0, len(transfers))
	for index, transfer := range transfers {
		for _, item := range transfer.items {
			stock := tx.Stock(transfer.from, item.SKU)
			stock.OnHand -= item.Quantity
			tx.SetStock(stock)
		}
		shipment := Shipment{
			ID:                fmt.Sprintf("SHP-%s-%d", planID, index+1),
			PlanID:            planID,
			RequestID:         request.ID,
			FromWarehouseID:   transfer.from,
			ToWarehouseID:     transfer.to,
			PathWarehouseIDs:  transfer.path,
			Items:             transfer.items,
			CostKopecks:       transfer.cost,
			ExpectedArrivalAt: now.Add(time.Duration(transfer.duration) * time.Minute),
			Status:            ShipmentInTransit,
		}
		tx.AddShipment(shipment)
		shipments = append(shipments, shipment)
	}
	for sku, quantity := range local {
		tx.AddHold(request.ID, request.WarehouseID, sku, quantity)
	}
	tx.SetRequestStatus(request.ID, StatusWaitingDelivery)
	if holdsCover(tx, request) {
		reserveFromHolds(tx, request)
	}
	ids := make([]string, 0, len(shipments))
	for _, shipment := range shipments {
		ids = append(ids, shipment.ID)
	}
	tx.AddPlanShipments(planID, ids)
	return shipments
}

func holdsCover(tx *Tx, request Request) bool {
	held := tx.Holds(request.ID)
	for _, item := range request.Items {
		if held[item.SKU] < item.Quantity {
			return false
		}
	}
	return true
}

func reserveFromHolds(tx *Tx, request Request) {
	for _, item := range request.Items {
		tx.ReleaseHold(request.ID, request.WarehouseID, item.SKU, item.Quantity)
		tx.AddReserved(request.WarehouseID, item.SKU, item.Quantity)
	}
	tx.SetRequestStatus(request.ID, StatusReserved)
}

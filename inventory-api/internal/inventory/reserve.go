package inventory

import (
	"maps"
	"slices"

	"rtk-hackaton/reservation"
)

const DefaultWarehouse = "default"

func singleDataset(id string, input *reservation.Dataset) Dataset {
	dataset := Dataset{ID: id, Mode: ModeSingle, Warehouses: []Warehouse{{ID: DefaultWarehouse, Name: "Основной склад"}}}
	for sku, quantity := range input.Stock {
		dataset.Stock = append(dataset.Stock, StockItem{WarehouseID: DefaultWarehouse, SKU: sku, OnHand: quantity, Reserved: quantity - input.Free[sku]})
	}
	for _, entry := range input.Requests {
		request := Request{ID: entry.ID, WarehouseID: DefaultWarehouse, Priority: int32(entry.Priority), Status: RequestStatus(entry.Status)}
		for _, sku := range slices.Sorted(maps.Keys(entry.Items)) {
			request.Items = append(request.Items, ItemQuantity{SKU: sku, Quantity: entry.Items[sku]})
		}
		dataset.Requests = append(dataset.Requests, request)
	}
	return dataset
}

func (s *Service) ImportSingle(dataset *reservation.Dataset) (StateView, error) {
	var view StateView
	_, err := s.write(func(tx *Tx) error {
		if len(tx.InTransitShipments()) > 0 {
			return newError(CodeShipmentsInTransit, "Нельзя заменить набор, пока есть грузы в пути")
		}
		tx.ReplaceDataset(singleDataset(s.newID(), dataset))
		view = tx.StateView()
		return nil
	})
	return view, err
}

func (s *Service) CancelReservation(id, expectedVersion string) (StateView, error) {
	var view StateView
	_, err := s.write(func(tx *Tx) error {
		if err := tx.checkVersion(expectedVersion); err != nil {
			return err
		}
		request, found := tx.Request(id)
		if !found {
			return newError(CodeRequestNotFound, "Заявка не найдена")
		}
		if request.Status != StatusReserved {
			return newError(CodeConflict, "У заявки нет действующего резерва")
		}
		tx.BumpVersion()
		for _, item := range request.Items {
			tx.AddReserved(request.WarehouseID, item.SKU, -item.Quantity)
		}
		tx.SetRequestStatus(id, StatusCancelled)
		tx.allocate()
		view = tx.StateView()
		return nil
	})
	return view, err
}

func (tx *Tx) allocate() {
	for _, request := range tx.WaitingRequests() {
		if len(tx.shortages(request)) != 0 {
			continue
		}
		for _, item := range request.Items {
			tx.AddReserved(request.WarehouseID, item.SKU, item.Quantity)
		}
		tx.SetRequestStatus(request.ID, StatusReserved)
	}
}

func (tx *Tx) shortages(request Request) []ItemQuantity {
	shortages := make([]ItemQuantity, 0)
	if request.Status != StatusWaiting && request.Status != StatusWaitingDelivery {
		return shortages
	}
	held := tx.Holds(request.ID)
	for _, item := range request.Items {
		free := tx.Stock(request.WarehouseID, item.SKU).Free()
		if quantity := item.Quantity - min(free, item.Quantity) - held[item.SKU]; quantity > 0 {
			shortages = append(shortages, ItemQuantity{SKU: item.SKU, Quantity: quantity})
		}
	}
	return shortages
}

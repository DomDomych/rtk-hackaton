package inventory

import "strings"

func (s *Service) CreateRequest(request Request, expectedVersion string) (StateView, error) {
	return s.CreateRequestWithMaterials(request, nil, expectedVersion)
}

func (s *Service) CreateRequestWithMaterials(request Request, fresh []NewRequestItem, expectedVersion string) (StateView, error) {
	var view StateView
	_, err := s.write(func(tx *Tx) error {
		if err := tx.checkVersion(expectedVersion); err != nil {
			return err
		}
		if err := validateIdentifier("id", request.ID); err != nil {
			return err
		}
		if _, exists := tx.Request(request.ID); exists {
			return newError(CodeRequestExists, "Заявка с таким номером уже существует")
		}
		if _, exists := tx.Warehouse(request.WarehouseID); !exists {
			return newError(CodeWarehouseNotFound, "Склад не найден")
		}
		if err := validatePriority(request.Priority); err != nil {
			return err
		}
		if len(request.Items)+len(fresh) > maxItemsPerList {
			return validationError("Слишком много материалов в заявке")
		}
		request.Items = cloneItems(request.Items)
		for _, item := range request.Items {
			if err := tx.requireMaterial(item.SKU); err != nil {
				return err
			}
		}
		for _, item := range fresh {
			material, err := tx.createMaterial("MAT-"+s.newID(), item.Name)
			if err != nil {
				return err
			}
			if item.InitialStock != nil {
				if *item.InitialStock <= 0 || *item.InitialStock > maxStockQuantity {
					return validationError("Начальный остаток материала вне допустимого диапазона")
				}
				tx.SetStock(StockItem{WarehouseID: request.WarehouseID, SKU: material.SKU, OnHand: *item.InitialStock})
			}
			request.Items = append(request.Items, ItemQuantity{SKU: material.SKU, Quantity: item.Quantity})
		}
		if _, err := validateItems("items", request.Items); err != nil {
			return err
		}
		tx.BumpVersion()
		request.CreatedAt = s.now().UTC()
		request.Status = StatusWaiting
		tx.SetRequest(request)
		tx.allocate()
		view = tx.StateView()
		return nil
	})
	return view, err
}

func (s *Service) CompleteRequest(id, expectedVersion string) (StateView, error) {
	var view StateView
	_, err := s.write(func(tx *Tx) error {
		if err := tx.checkVersion(expectedVersion); err != nil {
			return err
		}
		request, exists := tx.Request(id)
		if !exists {
			return newError(CodeRequestNotFound, "Заявка не найдена")
		}
		if request.Status != StatusReserved {
			return newError(CodeConflict, "Завершить можно только заявку с полным резервом")
		}
		tx.BumpVersion()
		for _, item := range request.Items {
			stock := tx.Stock(request.WarehouseID, item.SKU)
			stock.Reserved -= item.Quantity
			stock.OnHand -= item.Quantity
			if stock.OnHand == 0 {
				tx.DeleteStock(request.WarehouseID, item.SKU)
			} else {
				tx.SetStock(stock)
			}
		}
		tx.SetRequestStatus(id, StatusCompleted)
		tx.allocate()
		view = tx.StateView()
		return nil
	})
	return view, err
}

func (s *Service) SetStock(warehouseID, sku string, onHand int64, expectedVersion string) (StateView, error) {
	var view StateView
	_, err := s.write(func(tx *Tx) error {
		if err := tx.checkVersion(expectedVersion); err != nil {
			return err
		}
		if _, exists := tx.Warehouse(warehouseID); !exists {
			return newError(CodeWarehouseNotFound, "Склад не найден")
		}
		if err := validateIdentifier("sku", sku); err != nil {
			return err
		}
		if err := tx.requireMaterial(sku); err != nil {
			return err
		}
		if onHand < 0 || onHand > maxStockQuantity {
			return validationError("Количество вне допустимого диапазона")
		}
		stock := tx.Stock(warehouseID, sku)
		if onHand < stock.Reserved+stock.Held {
			return newError(CodeConflict, "Нельзя уменьшить остаток ниже резерва и удержания")
		}
		if onHand == stock.OnHand {
			view = tx.StateView()
			return nil
		}
		tx.BumpVersion()
		if onHand == 0 {
			tx.DeleteStock(warehouseID, sku)
		} else {
			stock.OnHand = onHand
			tx.SetStock(stock)
		}
		tx.allocate()
		view = tx.StateView()
		return nil
	})
	return view, err
}

func (s *Service) AddStockMaterial(warehouseID, name string, onHand int64, expectedVersion string) (StateView, error) {
	var view StateView
	_, err := s.write(func(tx *Tx) error {
		if err := tx.checkVersion(expectedVersion); err != nil {
			return err
		}
		if _, exists := tx.Warehouse(warehouseID); !exists {
			return newError(CodeWarehouseNotFound, "Склад не найден")
		}
		if onHand <= 0 || onHand > maxStockQuantity {
			return validationError("Количество вне допустимого диапазона")
		}
		name = strings.TrimSpace(name)
		material, found := tx.findMaterial(name)
		if !found {
			var err error
			material, err = tx.createMaterial("MAT-"+s.newID(), name)
			if err != nil {
				return err
			}
		}
		stock := tx.Stock(warehouseID, material.SKU)
		if stock.OnHand > 0 {
			return newError(CodeStockExists, "Материал уже есть на складе. Измените его остаток в таблице")
		}
		stock.OnHand = onHand
		tx.SetStock(stock)
		tx.BumpVersion()
		tx.allocate()
		view = tx.StateView()
		return nil
	})
	return view, err
}

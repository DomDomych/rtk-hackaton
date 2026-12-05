package inventory

func (s *Service) CreateRequest(request Request, expectedVersion string) (StateView, error) {
	var view StateView
	_, err := s.write(func(tx *Tx) error {
		if err := tx.checkVersion(expectedVersion); err != nil {
			return err
		}
		if err := validateIdentifier("id", request.ID); err != nil {
			return err
		}
		if _, exists := tx.Request(request.ID); exists {
			return newError(CodeConflict, "Заявка с таким идентификатором уже существует")
		}
		if _, exists := tx.Warehouse(request.WarehouseID); !exists {
			return newError(CodeWarehouseNotFound, "Склад не найден")
		}
		if err := validatePriority(request.Priority); err != nil {
			return err
		}
		if _, err := validateItems("items", request.Items); err != nil {
			return err
		}
		tx.BumpVersion()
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

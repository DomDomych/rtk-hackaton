package inventory

type StateView struct {
	Materials  []Material
	DatasetID  string
	Version    string
	Mode       string
	Warehouses []Warehouse
	Requests   []RequestView
	Stock      []StockItem
}

type RequestView struct {
	ID          string
	WarehouseID string
	Priority    int32
	Status      RequestStatus
	Items       []ItemQuantity
	Shortages   []ItemQuantity
}

func (tx *Tx) StateView() StateView {
	requests := tx.Requests()
	views := make([]RequestView, 0, len(requests))
	for _, request := range requests {
		views = append(views, RequestView{
			ID:          request.ID,
			WarehouseID: request.WarehouseID,
			Priority:    request.Priority,
			Status:      request.Status,
			Items:       request.Items,
			Shortages:   tx.shortages(request),
		})
	}
	return StateView{
		Materials:  tx.Materials(),
		DatasetID:  tx.DatasetID(),
		Version:    tx.Version(),
		Mode:       tx.Mode(),
		Warehouses: tx.Warehouses(),
		Requests:   views,
		Stock:      tx.StockItems(),
	}
}

func (tx *Tx) Snapshot(requestID string) Snapshot {
	stock := make([]StockItem, 0)
	for _, item := range tx.StockItems() {
		if item.Free() > 0 {
			stock = append(stock, item)
		}
	}
	return Snapshot{
		DatasetID:       tx.DatasetID(),
		Version:         tx.Version(),
		RequestID:       requestID,
		Warehouses:      tx.Warehouses(),
		FreeStock:       stock,
		WaitingRequests: tx.WaitingRequests(),
		Routes:          tx.Routes(),
	}
}

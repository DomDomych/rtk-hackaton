package inventory

import (
	"fmt"
	"strings"
	"time"
)

func (tx *Tx) mergeDataset(dataset Dataset, importedAt time.Time) (StateView, error) {
	if tx.DatasetID() == "" {
		tx.SetDatasetID(dataset.ID)
		tx.setMode(dataset.Mode)
	}
	report := ImportReport{SkippedRequestIDs: []string{}}

	warehouseIDs := make(map[string]string, len(dataset.Warehouses))
	addedWarehouses := make(map[string]bool)
	for _, warehouse := range dataset.Warehouses {
		if _, exists := tx.Warehouse(warehouse.ID); exists {
			warehouseIDs[warehouse.ID] = warehouse.ID
			continue
		}
		if id := tx.warehouseByName(warehouse.Name); id != "" && warehouse.ID != DefaultWarehouse {
			warehouseIDs[warehouse.ID] = id
			continue
		}
		if warehouse.ID != DefaultWarehouse || len(tx.state.warehouses) != 0 {
			tx.setMode(ModeMulti)
		}
		tx.PutWarehouse(warehouse)
		warehouseIDs[warehouse.ID] = warehouse.ID
		addedWarehouses[warehouse.ID] = true
		report.AddedWarehouses++
	}

	warehouseID := func(id string) string {
		if mapped := warehouseIDs[id]; mapped != "" {
			return mapped
		}
		return id
	}
	materialIDs := make(map[string]string, len(dataset.Materials))
	for _, material := range dataset.Materials {
		if _, exists := tx.state.materials[material.SKU]; exists {
			materialIDs[material.SKU] = material.SKU
		} else if match, found := tx.findMaterial(material.Name); found {
			materialIDs[material.SKU] = match.SKU
		} else {
			tx.putMaterial(material)
			materialIDs[material.SKU] = material.SKU
		}
	}
	materialID := func(sku string) string {
		if mapped := materialIDs[sku]; mapped != "" {
			return mapped
		}
		if dataset.Mode == ModeSingle {
			tx.seedMaterial(sku)
			return sku
		}
		return tx.importMaterial(sku)
	}
	for _, item := range dataset.Stock {
		item.WarehouseID = warehouseID(item.WarehouseID)
		if !addedWarehouses[item.WarehouseID] {
			report.SkippedStockRows++
			continue
		}
		item.SKU = materialID(item.SKU)
		key := stockKey{WarehouseID: item.WarehouseID, SKU: item.SKU}
		if _, exists := tx.state.stock[key]; exists {
			return StateView{}, validationError("Остаток одного материала на складе указан дважды")
		}
		item.Reserved, item.Held = 0, 0
		tx.SetStock(item)
	}
	for _, request := range dataset.Requests {
		if _, exists := tx.Request(request.ID); exists {
			report.SkippedRequestIDs = append(report.SkippedRequestIDs, request.ID)
			continue
		}
		request.WarehouseID = warehouseID(request.WarehouseID)
		request.Items = cloneItems(request.Items)
		unique := make(map[string]bool, len(request.Items))
		for index := range request.Items {
			sku := materialID(request.Items[index].SKU)
			if unique[sku] {
				return StateView{}, validationError("Один материал указан в заявке дважды")
			}
			unique[sku] = true
			request.Items[index].SKU = sku
		}
		if request.CreatedAt.IsZero() {
			request.CreatedAt = importedAt
		}
		request.Status = StatusWaiting
		tx.SetRequest(request)
		report.AddedRequests++
	}
	for _, route := range dataset.Routes {
		route.FromWarehouseID = warehouseID(route.FromWarehouseID)
		route.ToWarehouseID = warehouseID(route.ToWarehouseID)
		if _, exists := tx.Route(route.FromWarehouseID, route.ToWarehouseID); !exists && route.FromWarehouseID != route.ToWarehouseID {
			tx.PutRoute(route)
		}
	}
	report.Changed = len(tx.undo) != 0
	if report.Changed {
		tx.BumpVersion()
		tx.allocate()
	}
	view := tx.StateView()
	view.ImportReport = &report
	return view, nil
}

func (tx *Tx) setMode(mode string) {
	if tx.state.mode == mode {
		return
	}
	old := tx.state.mode
	tx.recordUndo(func() { tx.state.mode = old })
	tx.state.mode = mode
}

func (tx *Tx) warehouseByName(name string) string {
	for _, warehouse := range tx.Warehouses() {
		if strings.EqualFold(warehouse.Name, name) {
			return warehouse.ID
		}
	}
	return ""
}

func (tx *Tx) importMaterial(code string) string {
	if _, exists := tx.state.materials[code]; exists {
		return code
	}
	if material, found := tx.findMaterial(code); found {
		return material.SKU
	}
	tx.putMaterial(Material{SKU: code, Name: code})
	return code
}

func (tx *Tx) seedMaterial(code string) {
	if _, exists := tx.state.materials[code]; exists {
		return
	}
	name := code
	for index := 2; ; index++ {
		if _, exists := tx.findMaterial(name); !exists {
			break
		}
		name = fmt.Sprintf("%s (%d)", code, index)
	}
	tx.putMaterial(Material{SKU: code, Name: name})
}

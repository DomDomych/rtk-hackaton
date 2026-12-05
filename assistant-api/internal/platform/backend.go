package platform

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strconv"
	"time"

	"rtk-hackaton/assistant-api/internal/assistant"
)

type Backend struct {
	Client      *http.Client
	Inventory   string
	Logistics   string
	Forecast    string
	Location    *time.Location
	ModelClient *http.Client
	ModelURL    string
	ModelName   string
}

type Problem struct{ Message string }

func (e Problem) Error() string { return e.Message }

func (b Backend) call(ctx context.Context, method, base, path string, body any, operation string) (json.RawMessage, error) {
	var reader io.Reader
	if body != nil {
		data, err := json.Marshal(body)
		if err != nil {
			return nil, err
		}
		reader = bytes.NewReader(data)
	}
	req, err := http.NewRequestWithContext(ctx, method, base+path, reader)
	if err != nil {
		return nil, err
	}
	if body != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	if operation != "" {
		req.Header.Set("Idempotency-Key", operation)
	}
	res, err := b.Client.Do(req)
	if err != nil {
		return nil, err
	}
	defer res.Body.Close()
	data, err := io.ReadAll(io.LimitReader(res.Body, 8<<20+1))
	if err != nil {
		return nil, err
	}
	if len(data) > 8<<20 {
		return nil, Problem{"Ответ слишком большой"}
	}
	if res.StatusCode >= 500 {
		return nil, fmt.Errorf("upstream returned %d", res.StatusCode)
	}
	if res.StatusCode >= 400 {
		var failure struct {
			Error struct {
				Message string `json:"message"`
				Code    string `json:"code"`
			} `json:"error"`
		}
		_ = json.Unmarshal(data, &failure)
		if failure.Error.Code == "STALE_VERSION" {
			return nil, Problem{"Данные изменились. Подготовьте новый черновик"}
		}
		if failure.Error.Message != "" {
			return nil, Problem{failure.Error.Message}
		}
		return nil, Problem{"Система отклонила операцию"}
	}
	if !json.Valid(data) {
		return nil, fmt.Errorf("invalid upstream JSON")
	}
	return data, nil
}

func (b Backend) State(ctx context.Context) (assistant.Snapshot, error) {
	var snapshot assistant.Snapshot
	raw, err := b.call(ctx, "GET", b.Inventory, "/api/inventory/state", nil, "")
	if err == nil {
		err = json.Unmarshal(raw, &snapshot)
	}
	return snapshot, err
}

func (b Backend) Read(ctx context.Context, a assistant.Action, d assistant.Draft, state assistant.Snapshot) (assistant.Result, error) {
	values := d.Values
	result := assistant.Result{Message: a.Label}
	var data any
	key := "requests"
	switch a.ID {
	case "list_requests", "get_request", "shortages":
		rows := make([]any, 0)
		for _, row := range state.Requests {
			if values["request"] != "" && row.ID != values["request"] {
				continue
			}
			if values["warehouse"] != "" && row.Warehouse != values["warehouse"] {
				continue
			}
			if values["status"] != "" && row.Status != values["status"] {
				continue
			}
			if values["priority"] != "" && strconv.Itoa(row.Priority) != values["priority"] {
				continue
			}
			if a.ID == "shortages" && len(row.Shortages) == 0 {
				continue
			}
			if sku := values["material"]; sku != "" {
				found := false
				for _, item := range row.Items {
					if item.SKU == sku {
						found = true
						break
					}
				}
				if !found {
					continue
				}
			}
			if values["start"] != "" || values["end"] != "" {
				if row.CreatedAt == nil {
					continue
				}
				day := row.CreatedAt.In(b.Location).Format(time.DateOnly)
				if (values["start"] != "" && day < values["start"]) || (values["end"] != "" && day > values["end"]) {
					continue
				}
			}
			if a.ID == "shortages" {
				rows = append(rows, map[string]any{"id": row.ID, "warehouseId": row.Warehouse, "status": row.Status, "priority": row.Priority, "shortages": row.Shortages})
			} else {
				rows = append(rows, row)
			}
		}
		data = rows
	case "list_warehouses":
		data = state.Warehouses
		key = "warehouses"
	case "list_materials":
		data = state.Materials
		key = "materials"
	case "list_stock":
		rows := make([]any, 0)
		var total, free int64
		warehouseNames := make(map[string]string)
		materialNames := make(map[string]string)
		for _, w := range state.Warehouses {
			warehouseNames[w.ID] = w.Name
		}
		for _, m := range state.Materials {
			materialNames[m.SKU] = m.Name
		}
		for _, row := range state.Stock {
			if values["warehouse"] != "" && row.Warehouse != values["warehouse"] {
				continue
			}
			if values["material"] != "" && row.SKU != values["material"] {
				continue
			}
			rows = append(rows, map[string]any{"warehouse": warehouseNames[row.Warehouse], "sku": row.SKU, "name": materialNames[row.SKU], "onHand": row.OnHand, "free": row.Free, "reserved": row.Reserved, "held": row.Held})
			total += row.OnHand
			free += row.Free
		}
		result.Data, _ = json.Marshal(map[string]any{"stock": rows, "onHand": total, "free": free})
		return result, nil
	case "list_routes", "list_shipments":
		path := "/api/inventory/routes"
		if a.ID == "list_shipments" {
			path = "/api/inventory/shipments"
		}
		raw, err := b.call(ctx, "GET", b.Inventory, path, nil, "")
		if err != nil {
			return result, err
		}
		if a.ID == "list_shipments" && values["request"] != "" {
			var payload struct {
				Shipments []json.RawMessage `json:"shipments"`
			}
			if err = json.Unmarshal(raw, &payload); err != nil {
				return result, err
			}
			rows := make([]json.RawMessage, 0)
			for _, row := range payload.Shipments {
				var record struct {
					Request string `json:"requestId"`
				}
				if json.Unmarshal(row, &record) == nil && record.Request == values["request"] {
					rows = append(rows, row)
				}
			}
			result.Data, _ = json.Marshal(map[string]any{"shipments": rows})
		} else {
			result.Data = raw
		}
		return result, nil
	case "export_result":
		result.Download = "/api/inventory/export"
		for _, warehouse := range state.Warehouses {
			if warehouse.ID == "default" {
				result.Download += "?warehouseId=default"
				break
			}
		}
		return result, nil
	case "export_requests":
		result.Download = "/api/inventory/requests/export"
		return result, nil
	case "plan_seasonal_purchase":
		months, err := strconv.Atoi(values["months"])
		if err != nil || (months != 1 && months != 3) {
			return result, Problem{"Горизонт должен быть 1 или 3 месяца"}
		}
		safety, err := strconv.Atoi(values["safetyPercent"])
		if err != nil || safety < 0 || safety > 40 {
			return result, Problem{"Страховой запас должен быть от 0 до 40%"}
		}
		query := url.Values{"warehouseId": {values["warehouse"]}, "from": {values["from"]}, "months": {values["months"]}, "safetyPercent": {values["safetyPercent"]}}
		if lead := values["leadTimeDays"]; lead != "" {
			days, err := strconv.Atoi(lead)
			if err != nil || days < 0 || days > 365 {
				return result, Problem{"Срок поставки должен быть от 0 до 365 дней"}
			}
			query.Set("leadTimeDays", lead)
		}
		raw, err := b.call(ctx, "GET", b.Forecast, "/api/forecast/purchase-plan?"+query.Encode(), nil, "")
		if err != nil {
			return result, err
		}
		var plan struct {
			HistorySource string   `json:"historySource"`
			Warnings      []string `json:"warnings"`
			Rows          []struct {
				SKU                 string `json:"sku"`
				Name                string `json:"name"`
				RecommendedPurchase *int64 `json:"recommendedPurchase"`
				EarlyPurchase       *int64 `json:"earlyPurchase"`
				Quality             string `json:"quality"`
			} `json:"rows"`
		}
		if err := json.Unmarshal(raw, &plan); err != nil {
			return result, err
		}
		rows := make([]map[string]any, 0, len(plan.Rows))
		for _, row := range plan.Rows {
			rows = append(rows, map[string]any{"sku": row.SKU, "name": row.Name, "recommendedPurchase": row.RecommendedPurchase, "earlyPurchase": row.EarlyPurchase, "quality": row.Quality})
		}
		result.Data, _ = json.Marshal(map[string]any{"purchasePlan": rows, "historySource": plan.HistorySource, "warnings": plan.Warnings})
		return result, nil
	default:
		return result, errors.New("unknown read action")
	}
	result.Data, _ = json.Marshal(map[string]any{key: data})
	return result, nil
}

func (b Backend) Execute(ctx context.Context, a assistant.Action, d assistant.Draft, attachment json.RawMessage, operation string) (assistant.Result, error) {
	v := d.Values
	result := assistant.Result{Message: a.Label}
	path, method, base := "/api/inventory", "POST", b.Inventory
	var body any
	write := map[string]any{"expectedVersion": d.Version}
	body = write
	quantity := func(key string) (int64, error) {
		number, err := strconv.ParseInt(v[key], 10, 64)
		if err != nil || number < 0 {
			return 0, Problem{"Введите целое неотрицательное число"}
		}
		return number, nil
	}
	switch a.ID {
	case "create_request":
		priority, err := quantity("priority")
		if err != nil || priority < 1 || priority > 3 {
			return result, Problem{"Допустимый приоритет от 1 до 3"}
		}
		existing, fresh := []map[string]any{}, []map[string]any{}
		for _, item := range d.Items {
			if item.SKU != "" {
				existing = append(existing, map[string]any{"sku": item.SKU, "quantity": item.Quantity})
			} else {
				newMaterial := map[string]any{"name": item.Name, "quantity": item.Quantity}
				if item.InitialStock != nil {
					newMaterial["initialStock"] = *item.InitialStock
				}
				fresh = append(fresh, newMaterial)
			}
		}
		path += "/requests"
		write["id"], write["warehouseId"], write["priority"], write["items"], write["newItems"] = v["id"], v["warehouse"], priority, existing, fresh
	case "cancel_request", "cancel_reservation", "complete_request":
		suffix := map[string]string{"cancel_request": "cancel", "cancel_reservation": "cancel-reservation", "complete_request": "complete"}[a.ID]
		path += "/requests/" + url.PathEscape(v["request"]) + "/" + suffix
	case "create_warehouse":
		path += "/warehouses"
		write["name"] = v["name"]
	case "create_material":
		path += "/materials"
		write["name"] = v["name"]
	case "rename_material":
		path += "/materials/" + url.PathEscape(v["material"])
		method = "PUT"
		write["name"] = v["name"]
	case "delete_material":
		path += "/materials/" + url.PathEscape(v["material"]) + "?expectedVersion=" + url.QueryEscape(d.Version)
		method, body = "DELETE", nil
	case "receive_stock":
		path += "/warehouses/" + url.PathEscape(v["warehouse"]) + "/stock-receipts"
		var items []map[string]any
		for _, item := range d.Items {
			if item.SKU == "" {
				return result, Problem{"Выберите существующие материалы из реестра"}
			}
			items = append(items, map[string]any{"sku": item.SKU, "quantity": item.Quantity})
		}
		write["items"] = items
	case "add_stock", "set_stock", "delete_stock":
		path += "/warehouses/" + url.PathEscape(v["warehouse"]) + "/stock"
		var number int64
		if a.ID != "delete_stock" {
			n, err := quantity("quantity")
			if err != nil {
				return result, err
			}
			number = n
		}
		write["onHand"] = number
		if a.ID == "add_stock" {
			write["name"] = v["name"]
		} else {
			method = "PUT"
			path += "/" + url.PathEscape(v["material"])
		}
	case "add_route", "edit_route", "delete_route":
		path += "/routes/" + url.PathEscape(v["from"]) + "/" + url.PathEscape(v["to"])
		if a.ID == "delete_route" {
			method, body = "DELETE", nil
			path += "?expectedVersion=" + url.QueryEscape(d.Version)
		} else {
			method = "PUT"
			cost, err := quantity("cost")
			if err != nil {
				return result, err
			}
			duration, err := quantity("duration")
			if err != nil || duration < 1 {
				return result, Problem{"Укажите положительное время в минутах"}
			}
			write["costPerUnitKopecks"], write["durationMinutes"] = cost, duration
			if a.ID == "add_route" {
				write["createOnly"] = true
			}
			if a.ID == "edit_route" {
				nextFrom, nextTo := v["newFrom"], v["newTo"]
				if nextFrom == "" {
					nextFrom = v["from"]
				}
				if nextTo == "" {
					nextTo = v["to"]
				}
				write["fromWarehouseId"], write["toWarehouseId"] = nextFrom, nextTo
			}
		}
	case "plan_delivery":
		base, path = b.Logistics, "/api/logistics/jobs"
		body = map[string]any{"datasetId": d.DatasetID, "requestId": v["request"], "expectedVersion": d.Version}
	case "dispatch_plan":
		base, path = b.Logistics, "/api/logistics/plans/"+url.PathEscape(v["plan"])+"/dispatch?requestId="+url.QueryEscape(v["request"])
		body = nil
	case "receive_shipment":
		path += "/shipments/" + url.PathEscape(v["shipment"]) + "/receive"
		body = nil
	case "import_json":
		path += "/import"
		var root map[string]json.RawMessage
		if err := json.Unmarshal(attachment, &root); err != nil || root == nil {
			return result, Problem{"Ожидается JSON-объект"}
		}
		if _, ok := root["warehouses"]; ok {
			path = "/api/inventory/multi/import"
		}
		body = attachment
	default:
		return result, errors.New("unknown execution action")
	}
	raw, err := b.call(ctx, method, base, path, body, operation)
	if err != nil {
		return result, err
	}
	if a.ID == "plan_delivery" {
		var job struct {
			ID string `json:"jobId"`
		}
		if err = json.Unmarshal(raw, &job); err != nil || job.ID == "" {
			return result, fmt.Errorf("invalid planning response")
		}
		result.JobID = job.ID
	} else {
		var selection struct {
			ImportReport json.RawMessage `json:"importReport"`
			Shipments    json.RawMessage `json:"shipments"`
		}
		if json.Unmarshal(raw, &selection) == nil && len(selection.ImportReport) > 0 {
			result.Data = selection.ImportReport
		}
		if a.ID == "dispatch_plan" && len(selection.Shipments) > 0 {
			result.Data = raw
		}
		result.Message = "Выполнено · " + a.Label
	}
	return result, nil
}

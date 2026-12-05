package forecast

import (
	"fmt"
	"math/big"
	"slices"
	"strings"
	"time"
)

const DateLayout = "2006-01-02"

type Warehouse struct {
	ID   string `json:"id"`
	Name string `json:"name"`
}

type Material struct {
	SKU  string `json:"sku"`
	Name string `json:"name"`
}

type Quantity struct {
	SKU      string `json:"sku"`
	Quantity int64  `json:"quantity"`
}

type Stock struct {
	WarehouseID string `json:"warehouseId"`
	SKU         string `json:"sku"`
	Free        int64  `json:"free"`
}

type Request struct {
	WarehouseID string     `json:"warehouseId"`
	Status      string     `json:"status"`
	Items       []Quantity `json:"items"`
}

type Receipt struct {
	Key
	Available time.Time
	Quantity  int64
}

type Snapshot struct {
	DatasetID  string      `json:"datasetId"`
	Version    string      `json:"version"`
	Warehouses []Warehouse `json:"warehouses"`
	Materials  []Material  `json:"materials"`
	Stock      []Stock     `json:"stock"`
	Requests   []Request   `json:"requests"`
	Receipts   []Receipt   `json:"-"`
}

type Options struct {
	WarehouseID   string `json:"warehouseId"`
	From          string `json:"from"`
	Months        int    `json:"months"`
	SafetyPercent int    `json:"safetyPercent"`
	LeadTimeDays  *int   `json:"leadTimeDays"`
}

type Plan struct {
	DatasetID       string    `json:"datasetId"`
	Version         string    `json:"version"`
	HistoryRevision string    `json:"historyRevision"`
	HistorySource   string    `json:"historySource"`
	CalculatedAt    time.Time `json:"calculatedAt"`
	AsOf            string    `json:"asOf"`
	Period          Options   `json:"period"`
	Warnings        []string  `json:"warnings"`
	Rows            []Row     `json:"rows"`
}

type Row struct {
	SKU                 string    `json:"sku"`
	Name                string    `json:"name"`
	Forecast            *float64  `json:"forecast"`
	SafetyStock         *int64    `json:"safetyStock"`
	Backlog             int64     `json:"backlog"`
	FreeStock           int64     `json:"freeStock"`
	EligibleIncoming    int64     `json:"eligibleIncoming"`
	RecommendedPurchase *int64    `json:"recommendedPurchase"`
	EarlyPurchase       *int64    `json:"earlyPurchase"`
	HistoryMonthsUsed   int       `json:"historyMonthsUsed"`
	Quality             string    `json:"quality"`
	Months              []Monthly `json:"months"`
}

type Monthly struct {
	Month        string   `json:"month"`
	Forecast     *float64 `json:"forecast"`
	Receipts     int64    `json:"receipts"`
	Purchase     *int64   `json:"purchase"`
	Balance      *float64 `json:"balance"`
	OrderBy      string   `json:"orderBy,omitempty"`
	Urgent       bool     `json:"urgent,omitempty"`
	InPeriod     bool     `json:"inPeriod"`
	Observations []Sample `json:"observations"`
}

type Sample struct {
	Month  string `json:"month"`
	Demand int64  `json:"demand"`
	Weight int64  `json:"weight"`
}

type position struct {
	free, backlog int64
}

func (s Snapshot) positions() map[Key]position {
	positions := make(map[Key]position)
	for _, stock := range s.Stock {
		key := Key{stock.WarehouseID, stock.SKU}
		p := positions[key]
		p.free += stock.Free
		positions[key] = p
	}
	for _, request := range s.Requests {
		for _, item := range request.Items {
			key := Key{request.WarehouseID, item.SKU}
			p := positions[key]
			if request.Status == "waiting" {
				p.backlog += item.Quantity
			}
			positions[key] = p
		}
	}
	return positions
}

func Calculate(snapshot Snapshot, history History, options Options, now time.Time) (Plan, error) {
	start, err := ParseMonth(options.From)
	current := firstMonth(now)
	if err != nil || start.Before(current) || start.After(current.AddDate(0, 12, 0)) {
		return Plan{}, fmt.Errorf("Выберите начало периода от текущего месяца до 12 месяцев вперёд")
	}
	if (options.Months != 1 && options.Months != 3) || options.SafetyPercent < 0 || options.SafetyPercent > 40 ||
		(options.LeadTimeDays != nil && (*options.LeadTimeDays < 0 || *options.LeadTimeDays > 365)) {
		return Plan{}, fmt.Errorf("Допустимы 1 или 3 месяца, страховой запас от 0 до 40%% и срок поставки от 0 до 365 дней")
	}
	if !slices.ContainsFunc(snapshot.Warehouses, func(w Warehouse) bool { return w.ID == options.WarehouseID }) {
		return Plan{}, fmt.Errorf("Выбранный склад не найден")
	}
	result := Plan{
		DatasetID: snapshot.DatasetID, Version: snapshot.Version, HistoryRevision: history.Revision,
		HistorySource: history.Source, CalculatedAt: now, AsOf: now.Format(DateLayout), Period: options,
		Warnings: []string{}, Rows: []Row{},
	}
	if snapshot.Receipts == nil {
		result.Warnings = append(result.Warnings, "Свободные подтверждённые поставки не учтены. Складской снимок их не содержит.")
	}
	if slices.ContainsFunc(snapshot.Requests, func(request Request) bool {
		return request.WarehouseID == options.WarehouseID && request.Status == "waiting_delivery"
	}) {
		result.Warnings = append(result.Warnings, "Заявки в пути исключены из текущей потребности. Снимок не подтверждает обеспеченность каждой из них.")
	}
	if now.Day() > 1 {
		result.Warnings = append(result.Warnings, "Спрос текущего месяца оценён пропорционально оставшимся дням, включая сегодня.")
	}
	names := make(map[string]string, len(snapshot.Materials))
	for _, material := range snapshot.Materials {
		names[material.SKU] = material.Name
	}
	positions := snapshot.positions()
	for key := range history.series {
		if key.WarehouseID == options.WarehouseID {
			_, known := names[key.SKU]
			if _, exists := positions[key]; known && !exists {
				positions[key] = position{}
			}
		}
	}
	receipts := make(map[Key][]Receipt)
	for _, receipt := range snapshot.Receipts {
		if receipt.WarehouseID == options.WarehouseID && receipt.Quantity > 0 {
			receipts[receipt.Key] = append(receipts[receipt.Key], receipt)
			if _, exists := positions[receipt.Key]; !exists {
				positions[receipt.Key] = position{}
			}
		}
	}
	for key, p := range positions {
		if key.WarehouseID == options.WarehouseID {
			row := planRow(key.SKU, names[key.SKU], p, history.Records(key, now), receipts[key], options, now, start)
			result.Rows = append(result.Rows, row)
		}
	}
	slices.SortFunc(result.Rows, func(a, b Row) int { return strings.Compare(a.SKU, b.SKU) })
	return result, nil
}

func planRow(sku, name string, p position, records []Record, receipts []Receipt, options Options, now, start time.Time) Row {
	current := firstMonth(now)
	end := start.AddDate(0, options.Months, 0)
	row := Row{SKU: sku, Name: name, FreeStock: p.free, Backlog: p.backlog, Quality: "full", Months: []Monthly{}}
	history := make(map[string]int64, len(records))
	for _, record := range records {
		history[record.Month] = record.Demand
	}
	monthlyForecasts := make([]*big.Rat, 0, 15)
	total := new(big.Rat)
	knownPeriod := true
	for month := current; month.Before(end); month = month.AddDate(0, 1, 0) {
		inPeriod := !month.Before(start)
		demand, samples := estimate(history, month)
		if demand == nil {
			row.Quality = "insufficient"
			knownPeriod = knownPeriod && !inPeriod
		} else {
			if row.Quality == "full" && len(samples) < 3 {
				row.Quality = "limited"
			}
			if month.Equal(current) {
				days := month.AddDate(0, 1, -1).Day()
				demand.Mul(demand, big.NewRat(int64(days-now.Day()+1), int64(days)))
			}
			if inPeriod {
				total.Add(total, demand)
			}
		}
		if inPeriod {
			row.HistoryMonthsUsed += len(samples)
		}
		bucket := Monthly{Month: month.Format(MonthLayout), Forecast: number(demand), InPeriod: inPeriod, Observations: samples}
		monthlyForecasts = append(monthlyForecasts, demand)
		row.Months = append(row.Months, bucket)
	}
	if knownPeriod {
		row.Forecast = number(total)
		safety := ceil(new(big.Rat).Mul(total, big.NewRat(int64(options.SafetyPercent), 100)))
		row.SafetyStock = &safety
	}

	allocate(&row, monthlyForecasts, receipts, now, options.LeadTimeDays)
	return row
}

func estimate(history map[string]int64, target time.Time) (*big.Rat, []Sample) {
	samples := make([]Sample, 0, 3)
	var numerator, denominator int64
	for i, weight := range [...]int64{5, 3, 2} {
		month := target.AddDate(-i-1, 0, 0).Format(MonthLayout)
		if demand, ok := history[month]; ok {
			samples = append(samples, Sample{month, demand, weight})
			numerator += demand * weight
			denominator += weight
		}
	}
	if denominator == 0 {
		return nil, samples
	}
	return big.NewRat(numerator, denominator), samples
}

func allocate(row *Row, forecasts []*big.Rat, receipts []Receipt, now time.Time, lead *int) {
	slices.SortFunc(receipts, func(a, b Receipt) int { return a.Available.Compare(b.Available) })
	monthStart := time.Date(now.Year(), now.Month(), 1, 0, 0, 0, 0, now.Location())
	today := monthStart.AddDate(0, 0, now.Day()-1)
	balance := big.NewRat(row.FreeStock, 1)
	var purchaseTotal, earlyTotal int64
	known, knownEarly := true, true
	for i := range row.Months {
		bucket := &row.Months[i]
		due := monthStart.AddDate(0, i, 0)
		cutoff := due
		if i == 0 {
			due = today
			cutoff = now
		}
		for len(receipts) != 0 && !receipts[0].Available.After(cutoff) {
			bucket.Receipts += receipts[0].Quantity
			receipts = receipts[1:]
		}
		row.EligibleIncoming += bucket.Receipts
		last := i == len(row.Months)-1
		known = known && forecasts[i] != nil && (!last || row.SafetyStock != nil)
		if !known {
			knownEarly = knownEarly && bucket.InPeriod
			continue
		}
		balance.Add(balance, big.NewRat(bucket.Receipts, 1))
		need := new(big.Rat).Set(forecasts[i])
		if i == 0 {
			need.Add(need, big.NewRat(row.Backlog, 1))
		}
		gap := new(big.Rat).Sub(need, balance)
		if last {
			gap.Add(gap, big.NewRat(*row.SafetyStock, 1))
		}
		purchase := max(0, ceil(gap))
		bucket.Purchase = &purchase
		purchaseTotal += purchase
		if !bucket.InPeriod {
			earlyTotal += purchase
		}
		if purchase > 0 && lead != nil {
			order := due.AddDate(0, 0, -*lead)
			bucket.OrderBy = order.Format(DateLayout)
			bucket.Urgent = order.Before(today)
		}
		balance.Add(balance, big.NewRat(purchase, 1)).Sub(balance, need)
		bucket.Balance = number(balance)
	}
	if known {
		row.RecommendedPurchase = &purchaseTotal
	}
	if knownEarly {
		row.EarlyPurchase = &earlyTotal
	}
}

func number(ratio *big.Rat) *float64 {
	if ratio == nil {
		return nil
	}
	value, _ := ratio.Float64()
	return &value
}

func ceil(ratio *big.Rat) int64 {
	result, remainder := new(big.Int), new(big.Int)
	result.QuoRem(ratio.Num(), ratio.Denom(), remainder)
	if remainder.Sign() > 0 {
		return result.Int64() + 1
	}
	return result.Int64()
}

package forecast

import (
	"reflect"
	"testing"
	"time"
)

func TestForecastUsesOneWarehouseAndEligibleReceipts(t *testing.T) {
	month := time.Date(2027, time.January, 1, 0, 0, 0, 0, time.UTC)
	snapshot := Snapshot{
		DatasetID: "test", Version: "3",
		Warehouses: []Warehouse{{ID: "A"}, {ID: "B"}},
		Materials:  []Material{{SKU: "ONT"}},
		Stock:      []Stock{{"A", "ONT", 40}, {"B", "ONT", 999}},
		Requests: []Request{
			{"A", "waiting", []Quantity{{"ONT", 6}}},
			{"A", "waiting", []Quantity{{"ONT", 4}}},
			{"A", "waiting_delivery", []Quantity{{"ONT", 500}}},
			{"A", "reserved", []Quantity{{"ONT", 500}}},
			{"A", "completed", []Quantity{{"ONT", 500}}},
			{"A", "cancelled", []Quantity{{"ONT", 500}}},
			{"B", "waiting", []Quantity{{"ONT", 500}}},
		},
		Receipts: []Receipt{
			{Key{"A", "ONT"}, month.Add(10 * time.Hour), 30},
			{Key{"A", "ONT"}, month.AddDate(0, 1, 0), 500},
			{Key{"B", "ONT"}, month, 500},
		},
	}
	history := makeHistory(t, []Record{
		{"A", "ONT", "2026-01", 150}, {"A", "ONT", "2025-01", 120}, {"A", "ONT", "2024-01", 100},
		{"A", "ONT", "2027-01", 999}, {"B", "ONT", "2026-01", 999},
	})
	options := Options{WarehouseID: "A", From: "2027-01", Months: 1, SafetyPercent: 15}
	plan, err := Calculate(snapshot, history, options, month.Add(12*time.Hour))
	if err != nil || len(plan.Rows) != 1 {
		t.Fatalf("plan %+v, error %v", plan, err)
	}
	row := plan.Rows[0]
	if row.Quality != "full" || row.Forecast == nil || *row.Forecast != 131 || *row.SafetyStock != 20 ||
		row.FreeStock != 40 || row.Backlog != 10 || row.EligibleIncoming != 30 || *row.RecommendedPurchase != 91 ||
		row.HistoryMonthsUsed != 3 || len(plan.Warnings) != 1 {
		t.Fatalf("unexpected row %+v, warnings %v", row, plan.Warnings)
	}
}

func TestForecastWinterAndUnknownMonths(t *testing.T) {
	now := time.Date(2026, 11, 15, 18, 30, 0, 0, time.UTC)
	lead := 14
	snapshot := Snapshot{
		Warehouses: []Warehouse{{ID: "A"}},
		Materials:  []Material{{SKU: "ONT"}, {SKU: "UNKNOWN"}, {SKU: "ZERO"}},
		Stock:      []Stock{{"A", "ONT", 0}, {"A", "UNKNOWN", 0}, {"A", "ZERO", 10}},
	}
	history := makeHistory(t, []Record{
		{"A", "ONT", "2025-11", 30}, {"A", "ONT", "2025-12", 30},
		{"A", "ONT", "2026-01", 24}, {"A", "ONT", "2025-01", 40},
		{"A", "ONT", "2026-02", 30},
		{"A", "UNKNOWN", "2025-12", 0}, {"A", "UNKNOWN", "2026-01", 0}, {"A", "UNKNOWN", "2026-02", 0},
		{"A", "ZERO", "2025-11", 0}, {"A", "ZERO", "2025-12", 0}, {"A", "ZERO", "2026-01", 0}, {"A", "ZERO", "2026-02", 0},
	})
	options := Options{WarehouseID: "A", From: "2026-12", Months: 3, SafetyPercent: 15, LeadTimeDays: &lead}
	plan, err := Calculate(snapshot, history, options, now)
	if err != nil || len(plan.Rows) != 3 {
		t.Fatalf("plan %+v, error %v", plan, err)
	}
	active, unknown, zero := plan.Rows[0], plan.Rows[1], plan.Rows[2]
	if active.Quality != "limited" || *active.Forecast != 90 || *active.SafetyStock != 14 || *active.EarlyPurchase != 16 ||
		*active.RecommendedPurchase != 120 || active.Months[0].OrderBy != "2026-11-01" || !active.Months[0].Urgent ||
		active.Months[0].InPeriod || active.Months[3].Month != "2027-02" {
		t.Fatalf("unexpected winter plan %+v", active)
	}
	if unknown.Quality != "insufficient" || *unknown.Forecast != 0 || unknown.EarlyPurchase != nil || unknown.RecommendedPurchase != nil {
		t.Fatalf("unknown early demand should prevent recommendation: %+v", unknown)
	}
	if zero.Quality != "limited" || *zero.Forecast != 0 || *zero.RecommendedPurchase != 0 {
		t.Fatalf("zero demand is known: %+v", zero)
	}
	for _, invalid := range []int{-1, 41} {
		options.SafetyPercent = invalid
		if _, err := Calculate(snapshot, history, options, now); err == nil {
			t.Fatalf("safetyPercent %d accepted", invalid)
		}
	}
}

func TestNoHistoryAndDemoReproducibility(t *testing.T) {
	now := time.Date(2026, 12, 5, 0, 0, 0, 0, time.UTC)
	snapshot := Snapshot{Warehouses: []Warehouse{{ID: "A"}},
		Materials: []Material{{SKU: "ONT"}, {SKU: "CORD"}}, Stock: []Stock{{"A", "ONT", 100_000}, {"A", "CORD", 100_000}}}
	options := Options{WarehouseID: "A", From: "2026-12", Months: 1, SafetyPercent: 40}
	plan, err := Calculate(snapshot, makeHistory(t, nil), options, now)
	if err != nil || plan.Rows[0].Forecast != nil || plan.Rows[0].RecommendedPurchase != nil {
		t.Fatalf("missing history became a zero guarantee: %+v, %v", plan, err)
	}
	data, err := Demo(snapshot, now)
	if err != nil || len(data.Records) != 96 {
		t.Fatalf("bad demo history: %d rows, %v", len(data.Records), err)
	}
	history, raw, err := NewHistory(data)
	if err != nil {
		t.Fatal(err)
	}
	newDemo, _ := Demo(snapshot, now)
	again, newRaw, err := NewHistory(newDemo)
	if err != nil || history.Revision != again.Revision || !reflect.DeepEqual(raw, newRaw) {
		t.Fatal("demo output is not deterministic")
	}
	plan, err = Calculate(snapshot, history, options, now)
	if err != nil || *plan.Rows[0].RecommendedPurchase != 0 || *plan.Rows[1].RecommendedPurchase != 0 {
		t.Fatalf("free stock should cover demand: %+v, %v", plan, err)
	}
}

func TestBadHistory(t *testing.T) {
	entry := Record{"A", "ONT", "2025-02", 2}
	for _, invalid := range [][]Record{
		{entry, entry}, {{"A", "ONT", "2025-13", 2}}, {{"A", "ONT", "2025-02", -1}},
	} {
		if _, _, err := NewHistory(HistoryData{Source: "actual", Records: invalid}); err == nil {
			t.Fatalf("accepted invalid records: %+v", invalid)
		}
	}
}

func makeHistory(t *testing.T, data []Record) History {
	t.Helper()
	history, _, err := NewHistory(HistoryData{Source: "actual", Records: data})
	if err != nil {
		t.Fatal(err)
	}
	return history
}

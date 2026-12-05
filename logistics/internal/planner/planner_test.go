package planner

import (
	"encoding/json"
	"os"
	"reflect"
	"slices"
	"testing"
)

func TestPlansForDemo(t *testing.T) {
	snapshot := demoSnapshot(t)
	plans, shortages, err := Calculate(snapshot)
	if err != nil || len(plans) != 2 || len(shortages) != 0 {
		t.Fatalf("plans=%+v shortages=%+v err=%v", plans, shortages, err)
	}
	for i, want := range []struct {
		strategy       string
		cost, duration int64
		path           []string
	}{{Cheapest, 180, 40, []string{"B", "T", "A"}}, {Fastest, 320, 15, []string{"B", "A"}}} {
		plan := plans[i]
		if plan.Strategy != want.strategy || plan.TotalCost != want.cost || plan.ReadyIn != want.duration || len(plan.Transfers) != 2 {
			t.Fatalf("plan %+v", plan)
		}
		if !slices.Equal(plan.LocalHolds, []Item{{"CORD", 2}}) || !slices.Equal(plan.Projected, []string{"MA101"}) {
			t.Fatalf("plan %+v", plan)
		}
		for _, transfer := range plan.Transfers {
			if transfer.From == "B" && !slices.Equal(transfer.Path, want.path) {
				t.Fatalf("path %v", transfer.Path)
			}
		}
	}
	slices.Reverse(snapshot.Routes)
	slices.Reverse(snapshot.Stock)
	slices.Reverse(snapshot.Warehouses)
	again, _, err := Calculate(snapshot)
	if err != nil || !reflect.DeepEqual(plans, again) {
		t.Fatalf("different plans for reordered input: %+v, %v", again, err)
	}
}

func TestPlansWithLegacyPriority(t *testing.T) {
	snapshot := demoSnapshot(t)
	snapshot.Requests = append(snapshot.Requests, Request{
		ID: "legacy", Warehouse: "A", Priority: 100, Items: []Item{{SKU: "CORD", Quantity: 10}},
	})
	plans, _, err := Calculate(snapshot)
	if err != nil || len(plans) != 2 {
		t.Fatalf("legacy priority blocked planning: %+v, %v", plans, err)
	}
}

func TestResidualShortagesAndUnreachableDonor(t *testing.T) {
	snapshot := demoSnapshot(t)
	snapshot.Routes = slices.DeleteFunc(snapshot.Routes, func(route Route) bool { return route.From == "C" })
	plans, shortages, err := Calculate(snapshot)
	if err != nil || len(plans) != 0 || !slices.Equal(shortages, []Item{{"CORD", 2}}) {
		t.Fatalf("plans=%+v shortages=%+v err=%v", plans, shortages, err)
	}
}

func TestEquivalentPlansAreDeduplicated(t *testing.T) {
	snapshot := demoSnapshot(t)
	snapshot.Routes = slices.DeleteFunc(snapshot.Routes, func(route Route) bool { return route.To == "T" })
	plans, _, err := Calculate(snapshot)
	if err != nil || len(plans) != 1 || plans[0].Strategy != Cheapest {
		t.Fatalf("plans=%+v err=%v", plans, err)
	}
}

func demoSnapshot(t *testing.T) Snapshot {
	t.Helper()
	var fixture struct {
		Warehouses []struct{ ID string }
		Stock      []struct {
			WarehouseID, SKU string
			Quantity         int64
		}
		Requests []struct {
			ID, WarehouseID string
			Priority        int
			Items           map[string]int64
		}
		Routes []struct {
			FromWarehouseID, ToWarehouseID      string
			CostPerUnitKopecks, DurationMinutes int64
		}
	}
	raw, err := os.ReadFile("../../testdata/multi-warehouse-demo.json")
	if err != nil {
		t.Fatal(err)
	}
	if err = json.Unmarshal(raw, &fixture); err != nil {
		t.Fatal(err)
	}
	snapshot := Snapshot{DatasetID: "demo", Version: "1", RequestID: "MA101"}
	for _, warehouse := range fixture.Warehouses {
		snapshot.Warehouses = append(snapshot.Warehouses, warehouse.ID)
	}
	for _, stock := range fixture.Stock {
		snapshot.Stock = append(snapshot.Stock, Stock{stock.WarehouseID, Item{stock.SKU, stock.Quantity}})
	}
	for _, request := range fixture.Requests {
		line := Request{ID: request.ID, Warehouse: request.WarehouseID, Priority: request.Priority}
		for sku, quantity := range request.Items {
			line.Items = append(line.Items, Item{sku, quantity})
		}
		snapshot.Requests = append(snapshot.Requests, line)
	}
	for _, route := range fixture.Routes {
		snapshot.Routes = append(snapshot.Routes, Route{route.FromWarehouseID, route.ToWarehouseID, route.CostPerUnitKopecks, route.DurationMinutes})
	}
	return snapshot
}

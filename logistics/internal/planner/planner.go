package planner

import (
	"cmp"
	"container/heap"
	"errors"
	"maps"
	"math"
	"slices"

	"rtk-hackaton/reservation"
)

const Cheapest = "cheapest"
const Fastest = "fastest"

type Item struct {
	SKU      string `json:"sku"`
	Quantity int64  `json:"quantity"`
}

type Request struct {
	ID, Warehouse string
	Priority      int
	Items         []Item
}

type Stock struct {
	Warehouse string
	Item
}

type Route struct {
	From, To       string
	Cost, Duration int64
}

type Snapshot struct {
	DatasetID, Version, RequestID string
	Warehouses                    []string
	Stock                         []Stock
	Requests                      []Request
	Routes                        []Route
}

type Transfer struct {
	From     string   `json:"fromWarehouseId"`
	To       string   `json:"toWarehouseId"`
	Path     []string `json:"pathWarehouseIds"`
	Items    []Item   `json:"items"`
	Cost     int64    `json:"costKopecks"`
	Duration int64    `json:"durationMinutes"`
}

type Plan struct {
	Strategy   string     `json:"strategy"`
	TotalCost  int64      `json:"totalCostKopecks"`
	ReadyIn    int64      `json:"readyInMinutes"`
	Transfers  []Transfer `json:"transfers"`
	LocalHolds []Item     `json:"localHolds"`
	Projected  []string   `json:"projectedReservedRequestIds"`
}

var ErrSnapshot = errors.New("invalid planning snapshot")

func Calculate(snapshot Snapshot) ([]Plan, []Item, error) {
	stock, incoming, target, err := prepare(snapshot)
	if err != nil {
		return nil, nil, err
	}
	plans := []Plan{}
	for _, strategy := range []string{Cheapest, Fastest} {
		paths := shortestPaths(incoming, target.Warehouse, strategy)
		plan, shortages, err := build(stock, paths, target, strategy)
		if err != nil {
			return nil, nil, err
		}
		if len(shortages) > 0 || len(plan.Transfers) == 0 {
			return plans, shortages, nil
		}
		plan.Projected, err = simulate(stock, snapshot.Requests, target, plan)
		if err != nil {
			return nil, nil, err
		}
		if len(plans) == 0 || !sameTransfers(plans[0].Transfers, plan.Transfers) {
			plans = append(plans, plan)
		}
	}
	return plans, []Item{}, nil
}

func prepare(snapshot Snapshot) (map[string]map[string]int64, map[string][]Route, Request, error) {
	stock := make(map[string]map[string]int64)
	for _, id := range snapshot.Warehouses {
		if id == "" || stock[id] != nil {
			return nil, nil, Request{}, ErrSnapshot
		}
		stock[id] = make(map[string]int64)
	}
	for _, line := range snapshot.Stock {
		warehouse := stock[line.Warehouse]
		if _, ok := warehouse[line.SKU]; ok || warehouse == nil || line.SKU == "" || line.Quantity < 0 {
			return nil, nil, Request{}, ErrSnapshot
		}
		warehouse[line.SKU] = line.Quantity
	}
	incoming := make(map[string][]Route)
	edges := make(map[[2]string]bool)
	for _, route := range snapshot.Routes {
		key := [2]string{route.From, route.To}
		if edges[key] || stock[route.From] == nil || stock[route.To] == nil || route.From == route.To || route.Cost < 0 || route.Duration <= 0 {
			return nil, nil, Request{}, ErrSnapshot
		}
		edges[key] = true
		incoming[route.To] = append(incoming[route.To], route)
	}
	seen := make(map[string]bool)
	var target Request
	for _, request := range snapshot.Requests {
		if seen[request.ID] || request.ID == "" || stock[request.Warehouse] == nil || request.Priority < 1 || request.Priority > 3 || len(request.Items) == 0 {
			return nil, nil, Request{}, ErrSnapshot
		}
		seen[request.ID] = true
		items := make(map[string]bool)
		for _, item := range request.Items {
			if item.SKU == "" || item.Quantity <= 0 || items[item.SKU] {
				return nil, nil, Request{}, ErrSnapshot
			}
			items[item.SKU] = true
		}
		if request.ID == snapshot.RequestID {
			target = request
		}
	}
	if target.ID == "" {
		return nil, nil, Request{}, ErrSnapshot
	}
	return stock, incoming, target, nil
}

type path struct {
	nodes          []string
	cost, duration int64
}

type pathQueue struct {
	paths    []path
	strategy string
}

func (q pathQueue) Len() int           { return len(q.paths) }
func (q pathQueue) Less(i, j int) bool { return compare(q.paths[i], q.paths[j], q.strategy) < 0 }
func (q pathQueue) Swap(i, j int)      { q.paths[i], q.paths[j] = q.paths[j], q.paths[i] }
func (q *pathQueue) Push(value any)    { q.paths = append(q.paths, value.(path)) }
func (q *pathQueue) Pop() any {
	i := len(q.paths) - 1
	value := q.paths[i]
	q.paths[i] = path{}
	q.paths = q.paths[:i]
	return value
}

func compare(a, b path, strategy string) int {
	cost, duration := cmp.Compare(a.cost, b.cost), cmp.Compare(a.duration, b.duration)
	if strategy == Fastest {
		return cmp.Or(duration, cost, slices.Compare(a.nodes, b.nodes))
	}
	return cmp.Or(cost, duration, slices.Compare(a.nodes, b.nodes))
}

func shortestPaths(incoming map[string][]Route, destination, strategy string) map[string]path {
	start := path{nodes: []string{destination}}
	queue := pathQueue{paths: []path{start}, strategy: strategy}
	best := map[string]path{destination: start}
	settled := make(map[string]bool)
	for queue.Len() > 0 {
		current := heap.Pop(&queue).(path)
		id := current.nodes[0]
		if settled[id] {
			continue
		}
		settled[id] = true
		for _, route := range incoming[id] {
			if settled[route.From] || route.Cost > math.MaxInt64-current.cost || route.Duration > math.MaxInt64-current.duration {
				continue
			}
			next := path{nodes: append([]string{route.From}, current.nodes...), cost: current.cost + route.Cost, duration: current.duration + route.Duration}
			if previous, ok := best[route.From]; !ok || compare(next, previous, strategy) < 0 {
				best[route.From] = next
				heap.Push(&queue, next)
			}
		}
	}
	delete(best, destination)
	return best
}

func build(stock map[string]map[string]int64, paths map[string]path, target Request, strategy string) (Plan, []Item, error) {
	plan := Plan{Strategy: strategy, Transfers: []Transfer{}, LocalHolds: []Item{}}
	donors := slices.Collect(maps.Keys(paths))
	slices.SortFunc(donors, func(a, b string) int { return compare(paths[a], paths[b], strategy) })
	items := slices.Clone(target.Items)
	slices.SortFunc(items, func(a, b Item) int { return cmp.Compare(a.SKU, b.SKU) })
	shortages := []Item{}
	parts := make(map[string][]Item)
	for _, item := range items {
		local := min(item.Quantity, stock[target.Warehouse][item.SKU])
		if local > 0 {
			plan.LocalHolds = append(plan.LocalHolds, Item{item.SKU, local})
		}
		remaining := item.Quantity - local
		for _, donor := range donors {
			take := min(remaining, stock[donor][item.SKU])
			if take > 0 {
				parts[donor] = append(parts[donor], Item{item.SKU, take})
				remaining -= take
			}
			if remaining == 0 {
				break
			}
		}
		if remaining > 0 {
			shortages = append(shortages, Item{item.SKU, remaining})
		}
	}
	if len(shortages) > 0 {
		return plan, shortages, nil
	}
	for _, donor := range donors {
		items := parts[donor]
		if len(items) == 0 {
			continue
		}
		route := paths[donor]
		var cost int64
		for _, item := range items {
			if route.cost > 0 && item.Quantity > (math.MaxInt64-cost)/route.cost {
				return Plan{}, nil, ErrSnapshot
			}
			cost += route.cost * item.Quantity
		}
		if cost > math.MaxInt64-plan.TotalCost {
			return Plan{}, nil, ErrSnapshot
		}
		plan.TotalCost += cost
		plan.ReadyIn = max(plan.ReadyIn, route.duration)
		plan.Transfers = append(plan.Transfers, Transfer{donor, target.Warehouse, route.nodes, items, cost, route.duration})
	}
	return plan, shortages, nil
}

func simulate(stock map[string]map[string]int64, requests []Request, target Request, plan Plan) ([]string, error) {
	remaining := make(map[string]map[string]int64)
	for id, items := range stock {
		remaining[id] = maps.Clone(items)
	}
	required := make(map[string]int64)
	for _, item := range target.Items {
		required[item.SKU] = item.Quantity
	}
	consume := func(warehouse string, items []Item) bool {
		for _, item := range items {
			if item.Quantity <= 0 || remaining[warehouse][item.SKU] < item.Quantity || required[item.SKU] < item.Quantity {
				return false
			}
			remaining[warehouse][item.SKU] -= item.Quantity
			required[item.SKU] -= item.Quantity
		}
		return true
	}
	if !consume(target.Warehouse, plan.LocalHolds) {
		return nil, ErrSnapshot
	}
	for _, transfer := range plan.Transfers {
		if transfer.To != target.Warehouse || !consume(transfer.From, transfer.Items) {
			return nil, ErrSnapshot
		}
	}
	for _, quantity := range required {
		if quantity != 0 {
			return nil, ErrSnapshot
		}
	}
	waiting := make(map[string][]reservation.Request)
	for _, request := range requests {
		if request.ID == target.ID {
			continue
		}
		items := make(map[string]int64)
		for _, item := range request.Items {
			items[item.SKU] = item.Quantity
		}
		waiting[request.Warehouse] = append(waiting[request.Warehouse], reservation.Request{ID: request.ID, Priority: request.Priority, Items: items})
	}
	projected := []string{target.ID}
	for _, id := range slices.Sorted(maps.Keys(waiting)) {
		dataset, err := reservation.New(remaining[id], waiting[id])
		if err != nil {
			return nil, ErrSnapshot
		}
		for _, request := range dataset.Requests {
			if request.Status == reservation.Reserved {
				projected = append(projected, request.ID)
			}
		}
	}
	return projected, nil
}

func sameTransfers(a, b []Transfer) bool {
	if len(a) != len(b) {
		return false
	}
	byDonor := make(map[string]Transfer)
	for _, transfer := range a {
		byDonor[transfer.From] = transfer
	}
	for _, transfer := range b {
		other := byDonor[transfer.From]
		if !slices.Equal(transfer.Path, other.Path) || !slices.Equal(transfer.Items, other.Items) {
			return false
		}
	}
	return true
}

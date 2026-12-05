package inventory

import "time"

const (
	ModeMulti    = "multi"
	ModeSingle   = "single"
	EmptyVersion = "0"
)

type ItemQuantity struct {
	SKU      string
	Quantity int64
}

type Warehouse struct {
	ID   string
	Name string
}

type StockItem struct {
	WarehouseID string
	SKU         string
	OnHand      int64
	Reserved    int64
	Held        int64
}

func (s StockItem) Free() int64 {
	return s.OnHand - s.Reserved - s.Held
}

type Route struct {
	FromWarehouseID    string
	ToWarehouseID      string
	CostPerUnitKopecks int64
	DurationMinutes    int64
}

type RequestStatus string

const (
	StatusWaiting         RequestStatus = "waiting"
	StatusReserved        RequestStatus = "reserved"
	StatusWaitingDelivery RequestStatus = "waiting_delivery"
	StatusCancelled       RequestStatus = "cancelled"
	StatusCompleted       RequestStatus = "completed"
)

type Request struct {
	CreatedAt   time.Time `json:"createdAt,omitzero"`
	ID          string
	WarehouseID string
	Priority    int32
	Status      RequestStatus
	Items       []ItemQuantity
}

type ShipmentStatus string

const (
	ShipmentInTransit ShipmentStatus = "in_transit"
	ShipmentReceived  ShipmentStatus = "received"
)

type Shipment struct {
	ID                string
	PlanID            string
	RequestID         string
	FromWarehouseID   string
	ToWarehouseID     string
	PathWarehouseIDs  []string
	Items             []ItemQuantity
	CostKopecks       int64
	ExpectedArrivalAt time.Time
	Status            ShipmentStatus
}

type Transfer struct {
	FromWarehouseID  string
	ToWarehouseID    string
	PathWarehouseIDs []string
	Items            []ItemQuantity
	CostKopecks      int64
	DurationMinutes  int64
}

type DispatchPlan struct {
	PlanID     string
	DatasetID  string
	Version    string
	RequestID  string
	ExpiresAt  time.Time
	LocalHolds []ItemQuantity
	Transfers  []Transfer
}

type DispatchResult struct {
	Shipments []Shipment
	Version   string
}

type Snapshot struct {
	DatasetID       string
	Version         string
	RequestID       string
	Warehouses      []Warehouse
	FreeStock       []StockItem
	WaitingRequests []Request
	Routes          []Route
}

type Dataset struct {
	Materials  []Material
	ID         string
	Mode       string
	Warehouses []Warehouse
	Stock      []StockItem
	Requests   []Request
	Routes     []Route
}

func cloneItems(items []ItemQuantity) []ItemQuantity {
	if len(items) == 0 {
		return nil
	}
	cloned := make([]ItemQuantity, len(items))
	copy(cloned, items)
	return cloned
}

func cloneStrings(values []string) []string {
	if len(values) == 0 {
		return nil
	}
	cloned := make([]string, len(values))
	copy(cloned, values)
	return cloned
}

func quantitiesBySKU(items []ItemQuantity) map[string]int64 {
	quantities := make(map[string]int64, len(items))
	for _, item := range items {
		quantities[item.SKU] += item.Quantity
	}
	return quantities
}

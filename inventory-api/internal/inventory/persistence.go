package inventory

import (
	"context"
	"encoding/json"

	"rtk-hackaton/reservation"
)

type StoredState struct {
	DatasetID string
	Version   int64
	Data      []byte
}

type Persistence interface {
	Load(context.Context) (StoredState, error)
	Mutate(context.Context, func(StoredState) (StoredState, error)) error
}

type persistedState struct {
	Materials     []Material
	Mode          string
	Warehouses    []Warehouse
	Stock         []StockItem
	Routes        []Route
	Requests      []Request
	Shipments     []Shipment
	PlanShipments map[string][]string
	Holds         []persistedHold
}

type persistedHold struct {
	holdKey
	Quantity int64
}

func NewPersistentStore(backend Persistence) *Store {
	return &Store{backend: backend}
}

func (s *Store) read(ctx context.Context, fn func(*Tx) error) error {
	if s.backend == nil {
		return s.Read(fn)
	}
	stored, err := s.backend.Load(ctx)
	if err != nil {
		return err
	}
	tx, err := restore(stored)
	if err != nil {
		return err
	}
	return fn(tx)
}

func (s *Store) write(ctx context.Context, fn func(*Tx) error) (string, error) {
	if s.backend == nil {
		return s.Write(fn)
	}
	var version string
	err := s.backend.Mutate(ctx, func(stored StoredState) (StoredState, error) {
		tx, err := restore(stored)
		if err != nil {
			return StoredState{}, err
		}
		if err := fn(tx); err != nil {
			return StoredState{}, err
		}
		version = tx.Version()
		if tx.state.version == stored.Version {
			return stored, nil
		}
		return tx.persist()
	})
	return version, err
}

func restore(stored StoredState) (*Tx, error) {
	tx := &Tx{state: NewStore().state}
	if len(stored.Data) == 0 {
		tx.state.version = stored.Version
		return tx, nil
	}
	var data persistedState
	if err := json.Unmarshal(stored.Data, &data); err != nil {
		return nil, err
	}
	if data.Mode == "" {
		var legacy reservation.Dataset
		if err := json.Unmarshal(stored.Data, &legacy); err != nil {
			return nil, err
		}
		tx.ReplaceDataset(singleDataset(stored.DatasetID, &legacy))
	} else {
		tx.ReplaceDataset(Dataset{ID: stored.DatasetID, Mode: data.Mode, Warehouses: data.Warehouses,
			Stock: data.Stock, Requests: data.Requests, Routes: data.Routes})
		for _, shipment := range data.Shipments {
			tx.state.shipments[shipment.ID] = shipment
			tx.state.shipmentOrder = append(tx.state.shipmentOrder, shipment.ID)
		}
		if data.PlanShipments != nil {
			tx.state.planShipments = data.PlanShipments
		}
		for _, hold := range data.Holds {
			tx.state.holds[hold.holdKey] = hold.Quantity
		}
	}
	for _, material := range data.Materials {
		tx.putMaterial(material)
	}
	for _, item := range tx.StockItems() {
		tx.seedMaterial(item.SKU)
	}
	for _, request := range tx.Requests() {
		for _, item := range request.Items {
			tx.seedMaterial(item.SKU)
		}
	}
	for _, shipment := range tx.Shipments() {
		for _, item := range shipment.Items {
			tx.seedMaterial(item.SKU)
		}
	}
	tx.state.version = stored.Version
	tx.undo = nil
	return tx, nil
}

func (tx *Tx) persist() (StoredState, error) {
	data := persistedState{
		Materials: tx.Materials(),
		Mode:      tx.Mode(), Warehouses: tx.Warehouses(), Stock: tx.StockItems(), Routes: tx.Routes(),
		Requests: tx.Requests(), Shipments: tx.Shipments(), PlanShipments: tx.state.planShipments,
	}
	for key, quantity := range tx.state.holds {
		data.Holds = append(data.Holds, persistedHold{holdKey: key, Quantity: quantity})
	}
	raw, err := json.Marshal(data)
	return StoredState{DatasetID: tx.DatasetID(), Version: tx.state.version, Data: raw}, err
}

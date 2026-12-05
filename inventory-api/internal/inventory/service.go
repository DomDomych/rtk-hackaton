package inventory

import (
	"context"
	"crypto/rand"
	"errors"

	"rtk-hackaton/reservation"
)

const DefaultWarehouse = "default"

var (
	ErrNoDataset    = errors.New("dataset not found")
	ErrStaleVersion = errors.New("dataset version is stale")
)

type State struct {
	DatasetID string
	Version   string
	Dataset   *reservation.Dataset
}

type Store interface {
	Read(context.Context) (State, error)
	Update(context.Context, func(State) (State, error)) (State, error)
}

type Service struct {
	store Store
}

func New(store Store) *Service {
	return &Service{store: store}
}

func (s *Service) Import(ctx context.Context, dataset *reservation.Dataset) (State, error) {
	return s.store.Update(ctx, func(State) (State, error) {
		return State{DatasetID: rand.Text(), Dataset: dataset}, nil
	})
}

func (s *Service) State(ctx context.Context) (State, error) {
	state, err := s.store.Read(ctx)
	if err != nil {
		return State{}, err
	}
	if state.Dataset == nil {
		return State{}, ErrNoDataset
	}
	return state, nil
}

func (s *Service) Cancel(ctx context.Context, id, expectedVersion string) (State, error) {
	return s.store.Update(ctx, func(state State) (State, error) {
		if state.Dataset == nil {
			return State{}, ErrNoDataset
		}
		if expectedVersion != state.Version {
			return State{}, ErrStaleVersion
		}
		if err := state.Dataset.Cancel(id); err != nil {
			return State{}, err
		}
		return state, nil
	})
}

package jobs

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"

	"rtk-hackaton/logistics/internal/planner"
)

const (
	Queued    = "queued"
	Running   = "running"
	Completed = "completed"
	Failed    = "failed"
)

type Failure struct {
	Code    string `json:"code"`
	Message string `json:"message"`
}

type Problem struct {
	Status int
	Failure
}

func (p Problem) Error() string { return p.Code }

var (
	ErrQueueFull           = Problem{429, Failure{"QUEUE_FULL", "Очередь расчётов заполнена"}}
	ErrUnavailable         = Problem{503, Failure{"DEPENDENCY_UNAVAILABLE", "Зависимость логистики недоступна"}}
	ErrJobNotFound         = Problem{404, Failure{"JOB_NOT_FOUND", "Задача не найдена"}}
	ErrExpired             = Problem{410, Failure{"PLAN_EXPIRED", "Предпросмотр недоступен или истёк"}}
	ErrInvalid             = Problem{400, Failure{"INVALID_INPUT", "Некорректные данные запроса"}}
	ErrPlanRequestMismatch = Problem{409, Failure{"PLAN_REQUEST_MISMATCH", "План относится к другой заявке"}}
	ErrStale               = Problem{409, Failure{"STALE_PLAN", "План устарел"}}
	ErrInventoryNotFound   = Problem{404, Failure{"INVENTORY_NOT_FOUND", "Набор данных или заявка не найдены"}}
	ErrNotWaiting          = Problem{409, Failure{"REQUEST_NOT_WAITING", "Заявка больше не ожидает материалы"}}
	ErrDispatchNotFound    = errors.New("dispatch not found")
	ErrBusy                = errors.New("job already processing")
	ErrLeaseLost           = errors.New("job lease lost")
)

type Event struct {
	JobID       string    `json:"jobId"`
	DatasetID   string    `json:"datasetId"`
	RequestID   string    `json:"requestId"`
	RequestedAt time.Time `json:"requestedAt"`
	TraceID     string    `json:"traceId"`
	Version     string    `json:"version,omitempty"`
}

func ValidID(id string) bool {
	return id != "" && len(id) <= 256 && utf8.ValidString(id) && strings.TrimSpace(id) == id && strings.IndexFunc(id, unicode.IsControl) == -1
}

func (e Event) Valid() bool {
	return ValidID(e.JobID) && ValidID(e.DatasetID) && ValidID(e.RequestID) && ValidID(e.TraceID) &&
		(e.Version == "" || ValidID(e.Version)) && !e.RequestedAt.IsZero()
}

type Plan struct {
	planner.Plan
	ID        string    `json:"planId"`
	RequestID string    `json:"requestId"`
	ExpiresAt time.Time `json:"expiresAt"`
}

type StoredPlan struct {
	Plan
	DatasetID string `json:"datasetId"`
	Version   string `json:"version"`
}

type State struct {
	ID        string         `json:"jobId"`
	Status    string         `json:"status"`
	Plans     []Plan         `json:"plans"`
	Shortages []planner.Item `json:"shortages"`
	Error     *Failure       `json:"error"`
}

type Shipment struct {
	ID              string         `json:"id"`
	PlanID          string         `json:"planId"`
	RequestID       string         `json:"requestId"`
	From            string         `json:"fromWarehouseId"`
	To              string         `json:"toWarehouseId"`
	Path            []string       `json:"pathWarehouseIds"`
	Items           []planner.Item `json:"items"`
	Cost            int64          `json:"costKopecks"`
	ExpectedArrival time.Time      `json:"expectedArrivalAt"`
	Status          string         `json:"status"`
}

type DispatchResult struct {
	Shipments []Shipment `json:"shipments"`
	Version   string     `json:"version"`
}

type Store interface {
	Reuse(context.Context, string, func(context.Context) (State, error)) (State, error)
	Create(context.Context, State) error
	DropQueued(context.Context, string)
	Job(context.Context, string) (State, error)
	Begin(context.Context, string, string) (bool, error)
	Finish(context.Context, State, string, []StoredPlan, time.Duration) error
	Plan(context.Context, string) (StoredPlan, error)
	Fail(context.Context, State, time.Duration) error
}

type Publisher interface {
	Publish(context.Context, Event) error
}

type Inventory interface {
	Snapshot(context.Context, Event) (planner.Snapshot, error)
	Dispatch(context.Context, StoredPlan, string) (DispatchResult, error)
	FindDispatch(context.Context, string, string) (DispatchResult, error)
}

type Service struct {
	Store     Store
	Publisher Publisher
	Inventory Inventory
	PlanTTL   time.Duration
}

func (s Service) Submit(ctx context.Context, datasetID, requestID, version, traceID string) (State, error) {
	if !ValidID(datasetID) || !ValidID(requestID) || (version != "" && !ValidID(version)) {
		return State{}, ErrInvalid
	}
	if !ValidID(traceID) {
		traceID = rand.Text()
	}
	event := Event{
		JobID: rand.Text(), DatasetID: datasetID, RequestID: requestID,
		RequestedAt: time.Now().UTC(), TraceID: traceID, Version: version,
	}
	if event.Version == "" {
		snapshot, err := s.snapshot(ctx, event)
		if err != nil {
			return State{}, err
		}
		event.Version = snapshot.Version
	}
	key := sha256.Sum256([]byte(datasetID + "\x00" + requestID + "\x00" + event.Version))
	return s.Store.Reuse(ctx, hex.EncodeToString(key[:]), func(ctx context.Context) (State, error) {
		state := newState(event.JobID, Queued)
		if err := s.Store.Create(ctx, state); err != nil {
			return State{}, err
		}
		if err := s.Publisher.Publish(ctx, event); err != nil {
			if errors.Is(err, ErrQueueFull) {
				s.Store.DropQueued(ctx, event.JobID)
			}
			return State{}, err
		}
		return state, nil
	})
}

func (s Service) Dispatch(ctx context.Context, id, requestID, traceID string) (DispatchResult, error) {
	if !ValidID(id) || (requestID != "" && !ValidID(requestID)) {
		return DispatchResult{}, ErrInvalid
	}
	plan, err := s.Store.Plan(ctx, id)
	if err == nil && time.Now().Before(plan.ExpiresAt) {
		if requestID != "" && plan.RequestID != requestID {
			return DispatchResult{}, ErrPlanRequestMismatch
		}
		return s.Inventory.Dispatch(ctx, plan, traceID)
	}
	result, lookupErr := s.Inventory.FindDispatch(ctx, id, traceID)
	if errors.Is(lookupErr, ErrDispatchNotFound) {
		if err != nil && !errors.Is(err, ErrExpired) {
			return DispatchResult{}, err
		}
		return DispatchResult{}, ErrExpired
	}
	if lookupErr == nil && requestID != "" {
		for _, shipment := range result.Shipments {
			if shipment.RequestID != requestID {
				return DispatchResult{}, ErrPlanRequestMismatch
			}
		}
	}
	return result, lookupErr
}

func (s Service) Process(ctx context.Context, event Event) error {
	token := rand.Text()
	started, err := s.Store.Begin(ctx, event.JobID, token)
	if err != nil || !started {
		return err
	}
	state := newState(event.JobID, Completed)
	snapshot, err := s.snapshot(ctx, event)
	var stored []StoredPlan
	if err == nil {
		var options []planner.Plan
		options, state.Shortages, err = planner.Calculate(snapshot)
		expires := time.Now().UTC().Add(s.PlanTTL)
		for _, option := range options {
			plan := Plan{option, rand.Text(), event.RequestID, expires}
			stored = append(stored, StoredPlan{plan, snapshot.DatasetID, snapshot.Version})
			state.Plans = append(state.Plans, plan)
		}
	}
	if err != nil {
		state = newState(event.JobID, Failed)
		problem := Problem{422, Failure{"INVALID_SNAPSHOT", "Складской снимок не подходит для расчёта"}}
		if !errors.Is(err, planner.ErrSnapshot) && !errors.As(err, &problem) {
			problem = ErrUnavailable
		}
		state.Error = &problem.Failure
	}
	return s.Store.Finish(ctx, state, token, stored, s.PlanTTL)
}

func (s Service) Fail(ctx context.Context, event Event) error {
	state := newState(event.JobID, Failed)
	state.Error = &Failure{Code: "PROCESSING_FAILED", Message: "Лимит попыток расчёта исчерпан"}
	return s.Store.Fail(ctx, state, s.PlanTTL+time.Minute)
}

func (s Service) snapshot(ctx context.Context, event Event) (planner.Snapshot, error) {
	for attempt := 0; attempt < 3; attempt++ {
		snapshot, err := s.Inventory.Snapshot(ctx, event)
		if err == nil {
			if snapshot.DatasetID != event.DatasetID || snapshot.RequestID != event.RequestID || snapshot.Version == "" {
				return planner.Snapshot{}, planner.ErrSnapshot
			}
			if event.Version != "" && event.Version != snapshot.Version {
				return planner.Snapshot{}, ErrStale
			}
			return snapshot, nil
		}
		if !errors.Is(err, ErrUnavailable) || attempt == 2 {
			return planner.Snapshot{}, err
		}
		timer := time.NewTimer(time.Duration(attempt+1) * 250 * time.Millisecond)
		select {
		case <-ctx.Done():
			timer.Stop()
			return planner.Snapshot{}, ErrUnavailable
		case <-timer.C:
		}
	}
	return planner.Snapshot{}, ErrUnavailable
}

func newState(id, status string) State {
	return State{ID: id, Status: status, Plans: []Plan{}, Shortages: []planner.Item{}}
}

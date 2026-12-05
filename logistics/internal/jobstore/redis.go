package jobstore

import (
	"context"
	"crypto/rand"
	"encoding/json"
	"errors"
	"time"

	"github.com/redis/go-redis/v9"
	"rtk-hackaton/logistics/internal/jobs"
	"rtk-hackaton/logistics/internal/planner"
)

const pendingTTL = 2 * time.Hour
const leaseTTL = 30 * time.Second

type Store struct{ Client *redis.Client }

var unlockSubmission = redis.NewScript(`
if redis.call('GET', KEYS[1]) == ARGV[1] then return redis.call('DEL', KEYS[1]) end
return 0
`)

func (s Store) Reuse(ctx context.Context, key string, submit func(context.Context) (jobs.State, error)) (jobs.State, error) {
	key = "logistics:submission:" + key
	lock, token := key+":lock", rand.Text()
	for {
		id, err := s.Client.Get(ctx, key).Result()
		if err == nil {
			state, err := s.Job(ctx, id)
			if err == nil && (state.Status == jobs.Queued || state.Status == jobs.Running ||
				(state.Status == jobs.Completed && (len(state.Plans) == 0 || time.Now().Before(state.Plans[0].ExpiresAt)))) {
				return state, nil
			}
			if err != nil && !errors.Is(err, jobs.ErrJobNotFound) {
				return jobs.State{}, err
			}
		} else if !errors.Is(err, redis.Nil) {
			return jobs.State{}, jobs.ErrUnavailable
		}

		acquired, err := s.Client.SetNX(ctx, lock, token, 15*time.Second).Result()
		if err != nil {
			return jobs.State{}, jobs.ErrUnavailable
		}
		if acquired {
			return s.submitLocked(ctx, key, lock, token, id, submit)
		}
		timer := time.NewTimer(25 * time.Millisecond)
		select {
		case <-ctx.Done():
			timer.Stop()
			return jobs.State{}, jobs.ErrUnavailable
		case <-timer.C:
		}
	}
}

func (s Store) submitLocked(ctx context.Context, key, lock, token, observed string, submit func(context.Context) (jobs.State, error)) (jobs.State, error) {
	defer func() {
		release, cancel := context.WithTimeout(context.WithoutCancel(ctx), time.Second)
		defer cancel()
		_ = unlockSubmission.Run(release, s.Client, []string{lock}, token).Err()
	}()
	id, err := s.Client.Get(ctx, key).Result()
	if err != nil && !errors.Is(err, redis.Nil) {
		return jobs.State{}, jobs.ErrUnavailable
	}
	if id != "" && id != observed {
		return s.Job(ctx, id)
	}
	call, cancel := context.WithTimeout(ctx, 10*time.Second)
	defer cancel()
	state, err := submit(call)
	if err != nil {
		return jobs.State{}, err
	}
	record, cancelRecord := context.WithTimeout(context.WithoutCancel(ctx), time.Second)
	defer cancelRecord()
	if err := s.Client.Set(record, key, state.ID, pendingTTL).Err(); err != nil {
		return jobs.State{}, jobs.ErrUnavailable
	}
	return state, nil
}

func (s Store) Create(ctx context.Context, state jobs.State) error {
	raw, err := json.Marshal(state)
	if err != nil {
		return jobs.ErrUnavailable
	}
	if err = s.Client.Set(ctx, jobKey(state.ID), raw, pendingTTL).Err(); err != nil {
		return jobs.ErrUnavailable
	}
	return nil
}

var dropQueued = redis.NewScript(`
local raw = redis.call('GET', KEYS[1])
if raw and cjson.decode(raw).status == 'queued' then
  return redis.call('DEL', KEYS[1])
end
return 0
`)

func (s Store) DropQueued(ctx context.Context, id string) {
	_ = dropQueued.Run(ctx, s.Client, []string{jobKey(id)}).Err()
}

func (s Store) Job(ctx context.Context, id string) (jobs.State, error) {
	return get[jobs.State](ctx, s.Client, jobKey(id), jobs.ErrJobNotFound)
}

func (s Store) Plan(ctx context.Context, id string) (jobs.StoredPlan, error) {
	return get[jobs.StoredPlan](ctx, s.Client, planKey(id), jobs.ErrExpired)
}

var begin = redis.NewScript(`
local raw = redis.call('GET', KEYS[1])
if raw then
  local job = cjson.decode(raw)
  if job.status == 'completed' or job.status == 'failed' then return 0 end
end
if not redis.call('SET', KEYS[2], ARGV[1], 'NX', 'PX', ARGV[2]) then return -1 end
redis.call('SET', KEYS[1], ARGV[3], 'PX', ARGV[4])
return 1
`)

func (s Store) Begin(ctx context.Context, id, token string) (bool, error) {
	raw, err := json.Marshal(jobs.State{ID: id, Status: jobs.Running, Plans: []jobs.Plan{}, Shortages: []planner.Item{}})
	if err != nil {
		return false, jobs.ErrUnavailable
	}
	outcome, err := begin.Run(ctx, s.Client, []string{jobKey(id), leaseKey(id)}, token, leaseTTL.Milliseconds(), raw, pendingTTL.Milliseconds()).Int()
	if err != nil {
		return false, jobs.ErrUnavailable
	}
	if outcome < 0 {
		return false, jobs.ErrBusy
	}
	return outcome == 1, nil
}

var finish = redis.NewScript(`
if redis.call('GET', KEYS[2]) ~= ARGV[1] then return 0 end
for i = 3, #KEYS do
  redis.call('SET', KEYS[i], ARGV[i + 2], 'PX', ARGV[4])
end
redis.call('SET', KEYS[1], ARGV[2], 'PX', ARGV[3])
redis.call('DEL', KEYS[2])
return 1
`)

func (s Store) Finish(ctx context.Context, state jobs.State, token string, plans []jobs.StoredPlan, ttl time.Duration) error {
	raw, err := json.Marshal(state)
	if err != nil {
		return jobs.ErrUnavailable
	}
	keys := []string{jobKey(state.ID), leaseKey(state.ID)}
	args := []any{token, raw, (ttl + time.Minute).Milliseconds(), ttl.Milliseconds()}
	for _, plan := range plans {
		raw, err := json.Marshal(plan)
		if err != nil {
			return jobs.ErrUnavailable
		}
		keys = append(keys, planKey(plan.ID))
		args = append(args, raw)
	}
	saved, err := finish.Run(ctx, s.Client, keys, args...).Int()
	if err != nil {
		return jobs.ErrUnavailable
	}
	if saved != 1 {
		return jobs.ErrLeaseLost
	}
	return nil
}

var fail = redis.NewScript(`
local raw = redis.call('GET', KEYS[1])
if raw then
  local job = cjson.decode(raw)
  if job.status == 'completed' or job.status == 'failed' then return 0 end
end
if redis.call('EXISTS', KEYS[2]) == 1 then return -1 end
redis.call('SET', KEYS[1], ARGV[1], 'PX', ARGV[2])
return 1
`)

func (s Store) Fail(ctx context.Context, state jobs.State, ttl time.Duration) error {
	raw, err := json.Marshal(state)
	if err != nil {
		return jobs.ErrUnavailable
	}
	result, err := fail.Run(ctx, s.Client, []string{jobKey(state.ID), leaseKey(state.ID)}, raw, ttl.Milliseconds()).Int()
	if err != nil {
		return jobs.ErrUnavailable
	}
	if result == -1 {
		return jobs.ErrBusy
	}
	return nil
}

func get[T any](ctx context.Context, client *redis.Client, key string, missing error) (T, error) {
	var value T
	raw, err := client.Get(ctx, key).Bytes()
	if errors.Is(err, redis.Nil) {
		return value, missing
	}
	if err != nil || json.Unmarshal(raw, &value) != nil {
		return value, jobs.ErrUnavailable
	}
	return value, nil
}

func jobKey(id string) string   { return "logistics:job:" + id }
func planKey(id string) string  { return "logistics:plan:" + id }
func leaseKey(id string) string { return "logistics:lease:" + id }

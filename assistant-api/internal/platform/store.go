package platform

import (
	"context"
	"crypto/rand"
	"encoding/json"
	"errors"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
	"rtk-hackaton/assistant-api/internal/assistant"
)

type Store struct{ Pool *pgxpool.Pool }
type Job struct {
	ID     string          `json:"id"`
	Kind   string          `json:"kind"`
	Status string          `json:"status"`
	Result json.RawMessage `json:"result,omitempty"`
	Error  string          `json:"error,omitempty"`
	Text   string          `json:"text,omitempty"`
	Parent string          `json:"parent,omitempty"`
}
type Task struct {
	Job
	Attempt int
	Input   assistant.Input
	Source  *assistant.Draft
}

var ErrLimit = errors.New("active task limit")
var ErrDraft = errors.New("draft unavailable")

func (s Store) Init(ctx context.Context) error {
	return pgx.BeginFunc(ctx, s.Pool, func(tx pgx.Tx) error {
		_, err := tx.Exec(ctx, `SELECT pg_advisory_xact_lock(1875417622);
CREATE TABLE IF NOT EXISTS assistant_job(
id text PRIMARY KEY, owner text NOT NULL, kind text NOT NULL, status text NOT NULL DEFAULT 'queued',
input jsonb NOT NULL, draft jsonb, parent text UNIQUE, result jsonb, error text NOT NULL DEFAULT '',
created timestamptz NOT NULL DEFAULT now(), available timestamptz NOT NULL DEFAULT now(),
published timestamptz, lease timestamptz, lease_token text, attempts integer NOT NULL DEFAULT 0);
CREATE INDEX IF NOT EXISTS assistant_job_pending ON assistant_job(available,created) WHERE status IN ('queued','running');
CREATE INDEX IF NOT EXISTS assistant_job_owner ON assistant_job(owner,created DESC);`)
		return err
	})
}

func (s Store) Enqueue(ctx context.Context, owner, parent string, input assistant.Input, continuation bool) (Job, error) {
	var job Job
	err := pgx.BeginFunc(ctx, s.Pool, func(tx pgx.Tx) error {
		if _, err := tx.Exec(ctx, `SELECT pg_advisory_xact_lock(1875417623)`); err != nil {
			return err
		}
		kind := "interpret"
		var draft *assistant.Draft
		if parent != "" {
			existing := tx.QueryRow(ctx, `SELECT id,kind,status,result,error,COALESCE(parent,'') FROM assistant_job WHERE owner=$1 AND parent=$2`, owner, parent)
			err := existing.Scan(&job.ID, &job.Kind, &job.Status, &job.Result, &job.Error, &job.Parent)
			if err == nil {
				if !continuation && job.Kind == "execute" {
					return nil
				}
				return ErrDraft
			}
			if !errors.Is(err, pgx.ErrNoRows) {
				return err
			}
			var raw json.RawMessage
			var original assistant.Input
			var originalInput json.RawMessage
			if err = tx.QueryRow(ctx, `SELECT result,input FROM assistant_job WHERE owner=$1 AND id=$2 AND kind='interpret' AND status='done' AND created>now()-interval '30 minutes'`, owner, parent).Scan(&raw, &originalInput); err != nil {
				if errors.Is(err, pgx.ErrNoRows) {
					return ErrDraft
				}
				return err
			}
			var result assistant.Result
			if json.Unmarshal(raw, &result) != nil || result.Draft == nil || json.Unmarshal(originalInput, &original) != nil {
				return ErrDraft
			}
			draft = result.Draft
			if len(input.Attachment) == 0 {
				input.Attachment = original.Attachment
			}
			if !continuation {
				for key, val := range input.Values {
					draft.Values[key] = val
				}
				if input.Items != nil {
					draft.Items = input.Items
				}
				action, ok := assistant.Find(draft.Action)
				if !ok {
					return ErrDraft
				}
				if err = assistant.Validate(action, *draft, input.Attachment); err != nil {
					return Problem{err.Error()}
				}
				kind = "execute"
			}
		}
		var own, total int
		if err := tx.QueryRow(ctx, `SELECT count(*) FILTER(WHERE owner=$1),count(*) FROM assistant_job WHERE status IN ('queued','running')`, owner).Scan(&own, &total); err != nil {
			return err
		}
		if own >= 6 || total >= 200 {
			return ErrLimit
		}
		id := rand.Text()
		_, err := tx.Exec(ctx, `INSERT INTO assistant_job(id,owner,kind,input,draft,parent) VALUES($1,$2,$3,$4,$5,NULLIF($6,''))`, id, owner, kind, input, draft, parent)
		job = Job{ID: id, Kind: kind, Status: "queued", Parent: parent}
		return err
	})
	return job, err
}

func (s Store) Get(ctx context.Context, owner, id string) (Job, error) {
	var job Job
	err := s.Pool.QueryRow(ctx, `SELECT id,kind,status,result,error,COALESCE(input->>'text',''),COALESCE(parent,'') FROM assistant_job WHERE owner=$1 AND id=$2`, owner, id).Scan(&job.ID, &job.Kind, &job.Status, &job.Result, &job.Error, &job.Text, &job.Parent)
	return job, err
}

func (s Store) Recent(ctx context.Context, owner string) ([]Job, error) {
	rows, err := s.Pool.Query(ctx, `SELECT id,kind,status,result,error,COALESCE(input->>'text',''),COALESCE(parent,'') FROM assistant_job WHERE owner=$1 AND created>now()-interval '24 hours' ORDER BY created DESC LIMIT 20`, owner)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	result := make([]Job, 0)
	for rows.Next() {
		var job Job
		if err = rows.Scan(&job.ID, &job.Kind, &job.Status, &job.Result, &job.Error, &job.Text, &job.Parent); err != nil {
			return nil, err
		}
		result = append(result, job)
	}
	return result, rows.Err()
}

func (s Store) PublishNext(ctx context.Context, publish func(context.Context, string, string) error) (bool, error) {
	var sent bool
	err := pgx.BeginFunc(ctx, s.Pool, func(tx pgx.Tx) error {
		var id, kind string
		err := tx.QueryRow(ctx, `SELECT id,kind FROM assistant_job
WHERE (status='queued' OR (status='running' AND lease<now())) AND available<=now()
AND (published IS NULL OR (status='running' AND published<now()-interval '90 seconds')
OR (status='queued' AND published<now()-interval '5 minutes')) ORDER BY created
LIMIT 1 FOR UPDATE SKIP LOCKED`).Scan(&id, &kind)
		if errors.Is(err, pgx.ErrNoRows) {
			return nil
		}
		if err != nil {
			return err
		}
		if err = publish(ctx, kind, id); err != nil {
			return err
		}
		_, err = tx.Exec(ctx, `UPDATE assistant_job SET published=now() WHERE id=$1`, id)
		sent = err == nil
		return err
	})
	return sent, err
}

func (s Store) Claim(ctx context.Context, id, token string) (Task, error) {
	var task Task
	var raw, draft json.RawMessage
	err := s.Pool.QueryRow(ctx, `UPDATE assistant_job SET status='running',lease=now()+interval '60 seconds',lease_token=$2,attempts=attempts+1
WHERE id=$1 AND available<=now() AND (status='queued' OR (status='running' AND lease<now()))
RETURNING id,kind,attempts,input,draft`, id, token).Scan(&task.ID, &task.Kind, &task.Attempt, &raw, &draft)
	if err != nil {
		return task, err
	}
	if err = json.Unmarshal(raw, &task.Input); err != nil {
		return task, err
	}
	if len(draft) > 0 {
		err = json.Unmarshal(draft, &task.Source)
	}
	return task, err
}

func (s Store) Finish(ctx context.Context, id, token string, result assistant.Result, problem string) error {
	status := "done"
	if problem != "" {
		status = "failed"
	}
	_, err := s.Pool.Exec(ctx, `UPDATE assistant_job SET status=$3,result=$4,error=$5,lease=NULL,lease_token=NULL,
parent=CASE WHEN kind='interpret' AND $3='failed' THEN NULL ELSE parent END WHERE id=$1 AND lease_token=$2`, id, token, status, result, problem)
	return err
}

func (s Store) Retry(ctx context.Context, id, token string, delay time.Duration) error {
	_, err := s.Pool.Exec(ctx, `UPDATE assistant_job SET status='queued',published=NULL,lease=NULL,lease_token=NULL,available=now()+make_interval(secs => $3) WHERE id=$1 AND lease_token=$2`, id, token, delay.Seconds())
	return err
}

func (s Store) Cleanup(ctx context.Context) error {
	_, err := s.Pool.Exec(ctx, `DELETE FROM assistant_job WHERE status IN ('done','failed') AND created<now()-interval '24 hours'`)
	return err
}

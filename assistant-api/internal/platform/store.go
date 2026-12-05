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
	ID       string          `json:"id"`
	Kind     string          `json:"kind"`
	Status   string          `json:"status"`
	Result   json.RawMessage `json:"result,omitempty"`
	Error    string          `json:"error,omitempty"`
	Text     string          `json:"text,omitempty"`
	Parent   string          `json:"parent,omitempty"`
	ThreadID string          `json:"threadId"`
	RootText string          `json:"rootText,omitempty"`
}
type HistoryEntry struct {
	ID      string    `json:"id"`
	Text    string    `json:"text,omitempty"`
	Message string    `json:"message,omitempty"`
	Kind    string    `json:"kind"`
	Status  string    `json:"status"`
	Error   string    `json:"error,omitempty"`
	Created time.Time `json:"created"`
}

type Task struct {
	Job
	Owner   string
	Attempt int
	Input   assistant.Input
	Source  *assistant.Draft
}

var ErrLimit = errors.New("active task limit")
var ErrDraft = errors.New("draft unavailable")
var ErrHistoryBusy = errors.New("assistant history has active tasks")

const enqueueLock int64 = 1875417623

func (s Store) Init(ctx context.Context) error {
	return pgx.BeginFunc(ctx, s.Pool, func(tx pgx.Tx) error {
		_, err := tx.Exec(ctx, `SELECT pg_advisory_xact_lock(1875417622);
CREATE TABLE IF NOT EXISTS assistant_job(
id text PRIMARY KEY, owner text NOT NULL, kind text NOT NULL, status text NOT NULL DEFAULT 'queued',
input jsonb NOT NULL, draft jsonb, parent text UNIQUE, result jsonb, error text NOT NULL DEFAULT '',
created timestamptz NOT NULL DEFAULT now(), available timestamptz NOT NULL DEFAULT now(),
published timestamptz, lease timestamptz, lease_token text, attempts integer NOT NULL DEFAULT 0);
CREATE INDEX IF NOT EXISTS assistant_job_pending ON assistant_job(available,created) WHERE status IN ('queued','running');
CREATE INDEX IF NOT EXISTS assistant_job_owner ON assistant_job(owner,created DESC);
ALTER TABLE assistant_job ADD COLUMN IF NOT EXISTS thread_id text;
WITH RECURSIVE tree AS (
    SELECT id, owner, COALESCE(thread_id,id) AS root
    FROM assistant_job AS base WHERE (parent IS NULL OR NOT EXISTS (
        SELECT 1 FROM assistant_job AS prior WHERE prior.id=base.parent AND prior.owner=base.owner
    )) AND EXISTS (SELECT 1 FROM assistant_job WHERE thread_id IS NULL)
    UNION ALL
    SELECT child.id, child.owner, COALESCE(child.thread_id,tree.root) FROM assistant_job AS child
    JOIN tree ON child.parent=tree.id AND child.owner=tree.owner
)
UPDATE assistant_job AS job SET thread_id=tree.root FROM tree WHERE job.id=tree.id AND job.thread_id IS NULL;
ALTER TABLE assistant_job ALTER COLUMN thread_id SET NOT NULL;
CREATE INDEX IF NOT EXISTS assistant_job_thread ON assistant_job(owner,thread_id,created DESC);`)
		return err
	})
}

func (s Store) Enqueue(ctx context.Context, owner, parent string, input assistant.Input, continuation bool) (Job, error) {
	var job Job
	err := pgx.BeginFunc(ctx, s.Pool, func(tx pgx.Tx) error {
		if _, err := tx.Exec(ctx, `SELECT pg_advisory_xact_lock($1)`, enqueueLock); err != nil {
			return err
		}
		kind := "interpret"
		var threadID string
		var draft *assistant.Draft
		if parent != "" {
			existing := tx.QueryRow(ctx, `SELECT id,kind,status,result,error,COALESCE(parent,''),thread_id FROM assistant_job WHERE owner=$1 AND parent=$2`, owner, parent)
			err := existing.Scan(&job.ID, &job.Kind, &job.Status, &job.Result, &job.Error, &job.Parent, &job.ThreadID)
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
			if err = tx.QueryRow(ctx, `SELECT result,input,thread_id FROM assistant_job WHERE owner=$1 AND id=$2 AND kind='interpret' AND status='done' AND created>now()-interval '24 hours'`, owner, parent).Scan(&raw, &originalInput, &threadID); err != nil {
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
			for key, val := range input.Values {
				draft.Values[key] = val
			}
			if input.Items != nil {
				draft.Items = input.Items
			}
			if !continuation {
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
		if threadID == "" {
			threadID = id
		}
		_, err := tx.Exec(ctx, `INSERT INTO assistant_job(id,owner,kind,input,draft,parent,thread_id) VALUES($1,$2,$3,$4,$5,NULLIF($6,''),$7)`, id, owner, kind, input, draft, parent, threadID)
		job = Job{ID: id, Kind: kind, Status: "queued", Parent: parent, ThreadID: threadID}
		return err
	})
	return job, err
}

const jobColumns = `j.id,j.kind,j.status,j.result,j.error,COALESCE(j.input->>'text',''),
COALESCE(j.parent,''),j.thread_id,COALESCE(root.input->>'text','')`
const jobRoot = ` LEFT JOIN assistant_job AS root ON root.id=j.thread_id AND root.owner=j.owner `

func scanJob(row interface{ Scan(...any) error }) (Job, error) {
	var job Job
	err := row.Scan(&job.ID, &job.Kind, &job.Status, &job.Result, &job.Error, &job.Text, &job.Parent, &job.ThreadID, &job.RootText)
	return job, err
}

func (s Store) Get(ctx context.Context, owner, id string) (Job, error) {
	return scanJob(s.Pool.QueryRow(ctx, `SELECT `+jobColumns+` FROM assistant_job AS j `+jobRoot+`WHERE j.owner=$1 AND j.id=$2`, owner, id))
}

func (s Store) Recent(ctx context.Context, owner string) ([]Job, error) {
	rows, err := s.Pool.Query(ctx, `WITH recent AS (
        SELECT thread_id,max(created) AS updated FROM assistant_job WHERE owner=$1
        GROUP BY thread_id HAVING max(created)>now()-interval '24 hours' ORDER BY updated DESC LIMIT 20
    )
    SELECT `+jobColumns+` FROM recent
    CROSS JOIN LATERAL (
        (SELECT id FROM assistant_job WHERE owner=$1 AND thread_id=recent.thread_id ORDER BY created DESC,id DESC LIMIT 1)
        UNION
        (SELECT draft.id FROM assistant_job AS draft
        WHERE draft.owner=$1 AND draft.thread_id=recent.thread_id AND draft.result ? 'draft' AND draft.status='done'
        AND NOT EXISTS (SELECT 1 FROM assistant_job AS child WHERE child.parent=draft.id)
        ORDER BY draft.created DESC,draft.id DESC LIMIT 1)
    ) AS selected
    JOIN assistant_job AS j ON j.id=selected.id `+jobRoot+`ORDER BY recent.updated DESC,j.created DESC,j.id DESC`, owner)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	result := make([]Job, 0)
	for rows.Next() {
		job, err := scanJob(rows)
		if err != nil {
			return nil, err
		}
		result = append(result, job)
	}
	return result, rows.Err()
}

func (s Store) History(ctx context.Context, owner, threadID string) ([]HistoryEntry, error) {
	rows, err := s.Pool.Query(ctx, `SELECT id,COALESCE(input->>'text',''),COALESCE(result->>'message',''),kind,status,error,created
    FROM assistant_job WHERE owner=$1 AND thread_id=$2 ORDER BY created,id`, owner, threadID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	entries := make([]HistoryEntry, 0)
	for rows.Next() {
		var entry HistoryEntry
		if err = rows.Scan(&entry.ID, &entry.Text, &entry.Message, &entry.Kind, &entry.Status, &entry.Error, &entry.Created); err != nil {
			return nil, err
		}
		entries = append(entries, entry)
	}
	return entries, rows.Err()
}

func (s Store) RecentContext(ctx context.Context, owner, threadID string) ([]ChatTurn, error) {
	rows, err := s.Pool.Query(ctx, `SELECT COALESCE(input->>'text',''),COALESCE(result->>'message','') FROM assistant_job
WHERE owner=$1 AND thread_id=$2 AND status IN ('done','failed') ORDER BY created DESC,id DESC LIMIT 6`, owner, threadID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	turns := make([]ChatTurn, 0, 6)
	for rows.Next() {
		var turn ChatTurn
		if err := rows.Scan(&turn.Text, &turn.Message); err != nil {
			return nil, err
		}
		turns = append(turns, turn)
	}
	for i, j := 0, len(turns)-1; i < j; i, j = i+1, j-1 {
		turns[i], turns[j] = turns[j], turns[i]
	}
	return turns, rows.Err()
}

func (s Store) ClearHistory(ctx context.Context, owner string) error {
	return pgx.BeginFunc(ctx, s.Pool, func(tx pgx.Tx) error {
		if _, err := tx.Exec(ctx, `SELECT pg_advisory_xact_lock($1)`, enqueueLock); err != nil {
			return err
		}
		var active bool
		if err := tx.QueryRow(ctx, `SELECT EXISTS (SELECT 1 FROM assistant_job WHERE owner=$1 AND status IN ('queued','running'))`, owner).Scan(&active); err != nil {
			return err
		}
		if active {
			return ErrHistoryBusy
		}
		_, err := tx.Exec(ctx, `DELETE FROM assistant_job WHERE owner=$1`, owner)
		return err
	})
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
	err := s.Pool.QueryRow(ctx, `UPDATE assistant_job SET status='running',lease=now()+interval '180 seconds',lease_token=$2,attempts=attempts+1
WHERE id=$1 AND available<=now() AND (status='queued' OR (status='running' AND lease<now()))
RETURNING id,kind,attempts,input,draft,thread_id,owner`, id, token).Scan(&task.ID, &task.Kind, &task.Attempt, &raw, &draft, &task.ThreadID, &task.Owner)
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

func (s Store) ReRoot(ctx context.Context, id string) error {
	_, err := s.Pool.Exec(ctx, `UPDATE assistant_job SET parent=NULL,thread_id=id WHERE id=$1`, id)
	return err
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
	_, err := s.Pool.Exec(ctx, `DELETE FROM assistant_job WHERE thread_id IN (SELECT thread_id FROM assistant_job GROUP BY thread_id HAVING max(created)<now()-interval '24 hours' AND bool_and(status IN ('done','failed')))`)
	return err
}

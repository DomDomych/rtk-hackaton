package platform

import (
	"context"
	"crypto/rand"
	"net/url"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
	"rtk-hackaton/assistant-api/internal/assistant"
)

func TestOpenQuestionRestoresAfterReload(t *testing.T) {
	dsn := os.Getenv("TEST_DATABASE_URL")
	if dsn == "" {
		t.Skip("TEST_DATABASE_URL is not set")
	}
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	defer cancel()
	admin, err := pgx.Connect(ctx, dsn)
	if err != nil {
		t.Fatal(err)
	}
	defer admin.Close(ctx)
	schema := pgx.Identifier{"test_assistant_" + strings.ToLower(rand.Text())}.Sanitize()
	if _, err := admin.Exec(ctx, "CREATE SCHEMA "+schema); err != nil {
		t.Fatal(err)
	}
	defer admin.Exec(ctx, "DROP SCHEMA "+schema+" CASCADE")
	address, err := url.Parse(dsn)
	if err != nil {
		t.Fatal(err)
	}
	query := address.Query()
	query.Set("search_path", strings.Trim(schema, `"`))
	address.RawQuery = query.Encode()
	pool, err := pgxpool.New(ctx, address.String())
	if err != nil {
		t.Fatal(err)
	}
	defer pool.Close()
	store := Store{Pool: pool}
	if err := store.Init(ctx); err != nil {
		t.Fatal(err)
	}
	job, err := store.Enqueue(ctx, "owner", "", assistant.Input{Action: "create_request"}, false)
	if err != nil {
		t.Fatal(err)
	}
	task, err := store.Claim(ctx, job.ID, "lease")
	if err != nil || task.ThreadID != job.ThreadID {
		t.Fatalf("claim: %+v %v", task, err)
	}
	draft := assistant.Draft{Action: "create_request", Values: map[string]string{"id": "R003"}, Items: []assistant.Item{{Unresolved: "кабелей", Quantity: 5, Suggestions: []string{"CAB3", "CAB5"}}}}
	if err := store.Finish(ctx, job.ID, "lease", assistant.Result{Draft: &draft, Message: "Какой материал?"}, ""); err != nil {
		t.Fatal(err)
	}
	reloaded := Store{Pool: pool}
	jobs, err := reloaded.Recent(ctx, "owner")
	if err != nil || len(jobs) != 1 {
		t.Fatalf("recent: %+v %v", jobs, err)
	}
	entries, err := reloaded.History(ctx, "owner", job.ThreadID)
	if err != nil || len(entries) != 1 || entries[0].Message != "Какой материал?" {
		t.Fatalf("history: %+v %v", entries, err)
	}
	child, err := reloaded.Enqueue(ctx, "owner", job.ID, assistant.Input{Text: "трёхметровый", Values: map[string]string{"priority": "1"}}, true)
	if err != nil || child.ThreadID != job.ThreadID {
		t.Fatalf("continue: %+v %v", child, err)
	}
	continued, err := reloaded.Claim(ctx, child.ID, "second")
	if err != nil || continued.Source.Values["priority"] != "1" || continued.Source.Items[0].Quantity != 5 {
		t.Fatalf("manual state: %+v %v", continued, err)
	}
	if err := reloaded.Finish(ctx, child.ID, "second", assistant.Result{}, "Модель недоступна. Повторите команду"); err != nil {
		t.Fatal(err)
	}
	visible, err := reloaded.Recent(ctx, "owner")
	if err != nil {
		t.Fatal(err)
	}
	foundDraft := false
	for _, entry := range visible {
		if entry.ID == job.ID {
			foundDraft = true
		}
	}
	if !foundDraft {
		t.Fatalf("model failure closed previous draft: %+v", visible)
	}
}

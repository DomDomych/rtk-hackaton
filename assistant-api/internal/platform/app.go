package platform

import (
	"context"
	"crypto/rand"
	"encoding/json"
	"errors"
	"io"
	"log"
	"mime"
	"net/http"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"
	"rtk-hackaton/assistant-api/internal/assistant"
)

type App struct {
	Store   Store
	Backend Backend
	Router  *assistant.Router
}

func (a App) Process(ctx context.Context, id string) error {
	token := rand.Text()
	task, err := a.Store.Claim(ctx, id, token)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil
	}
	if err != nil {
		return err
	}
	callCtx, cancel := context.WithTimeout(ctx, 45*time.Second)
	result, err := a.process(callCtx, task)
	cancel()
	if err == nil {
		return a.Store.Finish(ctx, id, token, result, "")
	}
	var problem Problem
	if errors.As(err, &problem) {
		return a.Store.Finish(ctx, id, token, result, problem.Message)
	}
	log.Printf("assistant job=%s attempt=%d failed: %v", id, task.Attempt, err)
	if task.Attempt >= 3 {
		return a.Store.Finish(ctx, id, token, result, "Сервис временно недоступен. Повторите запрос")
	}
	return a.Store.Retry(ctx, id, token, time.Second<<task.Attempt)
}

func (a App) process(ctx context.Context, t Task) (assistant.Result, error) {
	if t.Confirm != nil {
		action, ok := assistant.Find(t.Confirm.Action)
		if !ok {
			return assistant.Result{}, Problem{"Действие недоступно"}
		}
		if action.Write && t.Confirm.Action != "import_json" && t.Confirm.Action != "dispatch_plan" && t.Confirm.Action != "receive_shipment" {
			snapshot, err := a.Backend.State(ctx)
			if err != nil {
				return assistant.Result{}, err
			}
			if (snapshot.Version != t.Confirm.Version || snapshot.DatasetID != t.Confirm.DatasetID) && t.Attempt == 1 {
				return assistant.Result{}, Problem{"Данные изменились. Подготовьте новый черновик"}
			}
		}
		if action.Write || action.ID == "plan_delivery" {
			return a.Backend.Execute(ctx, action, *t.Confirm, t.Input.Attachment, t.ID)
		}
		state, err := a.Backend.State(ctx)
		if err != nil {
			return assistant.Result{}, err
		}
		return a.Backend.Read(ctx, action, *t.Confirm, state)
	}
	actionID := t.Input.Action
	if actionID == "" && t.Input.Text == "" && len(t.Input.Attachment) > 0 {
		actionID = "import_json"
	}
	if actionID == "" {
		id, choices, err := a.Router.Match(ctx, t.Input.Text)
		if err != nil {
			return assistant.Result{}, err
		}
		if id == "" {
			return assistant.Result{Choices: choices, Message: "Какое действие выполнить?"}, nil
		}
		actionID = id
	}
	action, ok := assistant.Find(actionID)
	if !ok {
		return assistant.Result{}, Problem{"Действие недоступно"}
	}
	state, err := a.Backend.State(ctx)
	if err != nil {
		return assistant.Result{}, err
	}
	draft := assistant.Prefill(action, t.Input, state, time.Now().In(a.Backend.Location))
	if action.Write || (t.Input.Action != "" && t.Input.Text == "" && len(action.Fields) > 0) ||
		assistant.Validate(action, draft, t.Input.Attachment) != nil {
		return assistant.Result{Draft: &draft, Message: action.Label}, nil
	}
	if action.ID == "plan_delivery" {
		return a.Backend.Execute(ctx, action, draft, nil, t.ID)
	}
	return a.Backend.Read(ctx, action, draft, state)
}

func (a App) Handler() http.Handler {
	mux := http.NewServeMux()
	mux.HandleFunc("GET /healthz", func(w http.ResponseWriter, r *http.Request) {
		if err := a.Store.Pool.Ping(r.Context()); err != nil {
			respond(w, 503, map[string]string{"error": "Хранилище недоступно"})
			return
		}
		w.WriteHeader(204)
	})
	mux.HandleFunc("GET /api/assistant/actions", func(w http.ResponseWriter, r *http.Request) {
		owner(w, r)
		respond(w, 200, assistant.Catalog)
	})
	mux.HandleFunc("GET /api/assistant/jobs", func(w http.ResponseWriter, r *http.Request) {
		jobs, err := a.Store.Recent(r.Context(), owner(w, r))
		if err != nil {
			respond(w, 503, map[string]string{"error": "Чат временно недоступен"})
			return
		}
		respond(w, 200, jobs)
	})
	mux.HandleFunc("GET /api/assistant/jobs/{id}", func(w http.ResponseWriter, r *http.Request) {
		job, err := a.Store.Get(r.Context(), owner(w, r), r.PathValue("id"))
		if errors.Is(err, pgx.ErrNoRows) {
			respond(w, 404, map[string]string{"error": "Задание не найдено"})
			return
		}
		if err != nil {
			respond(w, 503, map[string]string{"error": "Чат временно недоступен"})
			return
		}
		respond(w, 200, job)
	})
	mux.HandleFunc("POST /api/assistant/messages", a.enqueue)
	mux.HandleFunc("POST /api/assistant/jobs/{id}/confirm", a.enqueue)
	return mux
}

func (a App) enqueue(w http.ResponseWriter, r *http.Request) {
	if media, _, err := mime.ParseMediaType(r.Header.Get("Content-Type")); err != nil || media != "application/json" {
		respond(w, 415, map[string]string{"error": "Ожидается JSON"})
		return
	}
	var input assistant.Input
	decoder := json.NewDecoder(http.MaxBytesReader(w, r.Body, 16<<20))
	decoder.DisallowUnknownFields()
	if err := decoder.Decode(&input); err != nil || decoder.Decode(new(any)) != io.EOF {
		respond(w, 400, map[string]string{"error": "Некорректный запрос или слишком большой файл"})
		return
	}
	if len(input.Attachment) > 0 && input.Attachment[0] == '"' {
		var file string
		if err := json.Unmarshal(input.Attachment, &file); err != nil || !json.Valid([]byte(file)) {
			respond(w, 422, map[string]string{"error": "Файл содержит некорректный JSON"})
			return
		}
		input.Attachment = json.RawMessage(file)
	}
	parent := r.PathValue("id")
	input.Text = strings.TrimSpace(input.Text)
	if len(input.Text) > 4000 || len(input.Attachment) > 8<<20 || len(input.Values) > 24 || len(input.Items) > 500 ||
		(parent == "" && input.Text == "" && input.Action == "" && len(input.Attachment) == 0) {
		respond(w, 422, map[string]string{"error": "Укажите команду или приложите файл допустимого размера"})
		return
	}
	if input.Action != "" {
		if _, ok := assistant.Find(input.Action); !ok {
			respond(w, 422, map[string]string{"error": "Действие неизвестно"})
			return
		}
	}
	job, err := a.Store.Enqueue(r.Context(), owner(w, r), parent, input)
	if err != nil {
		var problem Problem
		switch {
		case errors.Is(err, ErrLimit):
			respond(w, 429, map[string]string{"error": "Очередь заполнена. Повторите позже"})
		case errors.Is(err, ErrDraft):
			respond(w, 409, map[string]string{"error": "Черновик истёк или недоступен"})
		case errors.As(err, &problem):
			respond(w, 422, map[string]string{"error": problem.Message})
		default:
			log.Printf("assistant enqueue: %v", err)
			respond(w, 503, map[string]string{"error": "Чат временно недоступен"})
		}
		return
	}
	respond(w, 202, job)
}

func owner(w http.ResponseWriter, r *http.Request) string {
	if cookie, err := r.Cookie("xstack_assistant"); err == nil && len(cookie.Value) == 26 {
		return cookie.Value
	}
	value := rand.Text()
	http.SetCookie(w, &http.Cookie{Name: "xstack_assistant", Value: value, Path: "/api/assistant", HttpOnly: true, SameSite: http.SameSiteStrictMode, Secure: r.TLS != nil, MaxAge: 86400})
	return value
}

func respond(w http.ResponseWriter, status int, value any) {
	w.Header().Set("Content-Type", "application/json")
	w.Header().Set("Cache-Control", "no-store")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(value)
}

package platform

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"strings"
	"testing"
	"time"

	"rtk-hackaton/assistant-api/internal/assistant"
)

func TestCommonCommandsDoNotRequireModel(t *testing.T) {
	app := App{Backend: Backend{
		Inventory: "http://inventory",
		Location:  time.UTC,
		Client: &http.Client{Transport: transportFunc(func(r *http.Request) (*http.Response, error) {
			if r.URL.Path != "/api/inventory/state" || r.Method != http.MethodGet {
				t.Fatalf("unexpected dependency call: %s %s", r.Method, r.URL.Path)
			}
			return &http.Response{StatusCode: 200, Body: io.NopCloser(strings.NewReader(`{
				"datasetId":"test","version":"2","warehouses":[{"id":"default","name":"Основной склад"}],
				"requests":[{"id":"R101","warehouseId":"default","priority":1,"status":"reserved","items":[],"shortages":[]}]
			}`))}, nil
		})},
		ModelClient: &http.Client{Transport: transportFunc(func(r *http.Request) (*http.Response, error) {
			t.Fatalf("a known simple command called the model: %s", r.URL)
			return nil, errors.New("unexpected model call")
		})},
	}}
	for _, test := range []struct {
		text, action, field string
	}{
		{"Покажи заявку", "get_request", ""},
		{"Покажи заявку R999", "get_request", "R999"},
		{"Отменить заявку R101", "cancel_request", "R101"},
		{"Выполнить заявку R101", "complete_request", "R101"},
	} {
		result, err := app.process(context.Background(), Task{Input: assistant.Input{Text: test.text}})
		if err != nil || result.Draft == nil || result.Draft.Action != test.action || result.Draft.Values["request"] != test.field {
			t.Fatalf("%s: %+v, %v", test.text, result, err)
		}
	}
	for _, text := range []string{"Покажи заявку R101", "Покажи заявки", "Покажи остатки", "Покажи остатки на основном складе"} {
		result, err := app.process(context.Background(), Task{Input: assistant.Input{Text: text}})
		if err != nil || len(result.Data) == 0 || result.Draft != nil {
			t.Fatalf("%s: %+v, %v", text, result, err)
		}
	}
	result, err := app.process(context.Background(), Task{
		Job:   Job{Kind: "interpret"},
		Input: assistant.Input{Text: "r101"}, Source: &assistant.Draft{Action: "get_request"},
	})
	if err != nil || len(result.Data) == 0 {
		t.Fatalf("exact request reference did not close the question: %+v, %v", result, err)
	}
}

func TestRecoverRequestReference(t *testing.T) {
	state := assistant.Snapshot{}
	if err := json.Unmarshal([]byte(`[{"id":"R102"}]`), &state.Requests); err != nil {
		t.Fatal(err)
	}
	parsed := assistant.Interpretation{Action: "get_request", Items: []assistant.ItemEdit{{Material: "ONT", Quantity: 1, Operation: "add"}}}
	recoverRequestReference(&parsed, "Открой заявку R102", state)
	if parsed.Fields["request"] != "R102" || len(parsed.Items) != 0 {
		t.Fatalf("unexpected interpretation: %+v", parsed)
	}
}

func TestStructuredModelReceivesCurrentDraftAndHistory(t *testing.T) {
	draft := &assistant.Draft{Action: "create_request", Values: map[string]string{"id": "R003", "priority": "1"}, Items: []assistant.Item{{SKU: "ONT", Quantity: 7}}}
	backend := Backend{ModelURL: "http://ollama:11434", ModelName: "qwen3:test", ModelClient: &http.Client{Transport: transportFunc(func(r *http.Request) (*http.Response, error) {
		if r.URL.Path != "/api/chat" {
			t.Errorf("unexpected model path: %s", r.URL.Path)
		}
		var payload struct {
			Format   map[string]any `json:"format"`
			Messages []struct {
				Content string `json:"content"`
			} `json:"messages"`
		}
		if err := json.NewDecoder(r.Body).Decode(&payload); err != nil {
			t.Error(err)
		}
		if payload.Format["type"] != "object" || len(payload.Messages) != 2 {
			t.Error("model request lacks schema or context")
		}
		if !strings.Contains(payload.Messages[1].Content, `"quantity":7`) || !strings.Contains(payload.Messages[1].Content, "Какой материал?") || !strings.Contains(payload.Messages[1].Content, "поставь ONT два") {
			t.Error("model context is incomplete")
		}
		return &http.Response{StatusCode: 200, Body: io.NopCloser(strings.NewReader(`{"message":{"content":"{\"action\":\"create_request\",\"editType\":\"update\",\"fields\":{},\"items\":[{\"material\":\"ONT\",\"quantity\":2,\"operation\":\"set\"}]}"}}`))}, nil
	})}}
	parsed, err := backend.Interpret(context.Background(), "поставь ONT два", draft, []ChatTurn{{Text: "добавь кабелей", Message: "Какой материал?"}}, assistant.Snapshot{})
	if err != nil || parsed.EditType != "update" || len(parsed.Items) != 1 || parsed.Items[0].Quantity != 2 {
		t.Fatalf("interpret: %+v %v", parsed, err)
	}
}

func TestModelFailureDoesNotMutateDraft(t *testing.T) {
	draft := &assistant.Draft{Action: "create_request", Values: map[string]string{"id": "R003"}}
	backend := Backend{ModelURL: "http://ollama:11434", ModelName: "qwen3:test", ModelClient: &http.Client{Transport: transportFunc(func(*http.Request) (*http.Response, error) { return nil, errors.New("offline") })}}
	_, err := backend.Interpret(context.Background(), "поменяй приоритет", draft, nil, assistant.Snapshot{})
	if err == nil || draft.Values["id"] != "R003" {
		t.Fatalf("draft changed after failure: %+v %v", draft, err)
	}
}

func TestMalformedModelOutputDoesNotMutateDraft(t *testing.T) {
	draft := &assistant.Draft{Action: "create_request", Values: map[string]string{"id": "R003"}, Items: []assistant.Item{{SKU: "ONT", Quantity: 4}}}
	backend := Backend{ModelURL: "http://ollama:11434", ModelName: "qwen3:test", ModelClient: &http.Client{Transport: transportFunc(func(*http.Request) (*http.Response, error) {
		return &http.Response{StatusCode: 200, Body: io.NopCloser(strings.NewReader(`{"message":{"content":"not json"}}`))}, nil
	})}}
	_, err := backend.Interpret(context.Background(), "поставь ONT два", draft, nil, assistant.Snapshot{})
	if err == nil || draft.Items[0].Quantity != 4 {
		t.Fatalf("draft changed after malformed response: %+v %v", draft, err)
	}
}

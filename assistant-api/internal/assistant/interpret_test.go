package assistant

import (
	"encoding/json"
	"strings"
	"testing"
)

func chatState(t *testing.T) Snapshot {
	t.Helper()
	state := Snapshot{Version: "2", DatasetID: "demo", Warehouses: []Entry{{ID: "default", Name: "Главный склад"}}, Materials: []Entry{{SKU: "ONT", Name: "Терминал ONT"}, {SKU: "CORD", Name: "Шнур CORD"}, {SKU: "CAB3", Name: "Кабель 3м"}, {SKU: "CAB5", Name: "Кабель 5м"}}}
	if err := json.Unmarshal([]byte(`[{"id":"R001"},{"id":"R002"}]`), &state.Requests); err != nil {
		t.Fatal(err)
	}
	return state
}

func TestMultiItemAddAndSet(t *testing.T) {
	state := chatState(t)
	base := Draft{Action: "create_request", Values: map[string]string{"id": "R003", "warehouse": "default", "priority": "2"}, Items: []Item{{SKU: "ONT", Quantity: 3}}}
	add := Interpretation{Action: "create_request", EditType: "update", Fields: map[string]string{}, Items: []ItemEdit{{Material: "ONT", Quantity: 2, Operation: "add"}, {Material: "CORD", Quantity: 5, Operation: "add"}}}
	draft, question, err := ApplyInterpretation(base, add, state)
	if err != nil || question != "" || len(draft.Items) != 2 || draft.Items[0].Quantity != 5 || draft.Items[1].Quantity != 5 {
		t.Fatalf("add: %+v %q %v", draft.Items, question, err)
	}
	set := Interpretation{Action: "create_request", EditType: "update", Fields: map[string]string{}, Items: []ItemEdit{{Material: "ONT", Quantity: 2, Operation: "set"}}}
	draft, question, err = ApplyInterpretation(draft, set, state)
	if err != nil || question != "" || draft.Items[0].Quantity != 2 || draft.Items[1].Quantity != 5 {
		t.Fatalf("set: %+v %q %v", draft.Items, question, err)
	}
}

func TestAmbiguousMaterialRetainsQuantity(t *testing.T) {
	state := chatState(t)
	base := Draft{Action: "receive_stock", Values: map[string]string{"warehouse": "default"}}
	parsed := Interpretation{Action: "receive_stock", EditType: "update", Fields: map[string]string{}, Items: []ItemEdit{{Material: "кабелей", Quantity: 5, Operation: "add"}}}
	draft, question, err := ApplyInterpretation(base, parsed, state)
	if err != nil || !strings.Contains(question, "Какой материал") || len(draft.Items) != 1 || draft.Items[0].Quantity != 5 || len(draft.Items[0].Suggestions) != 2 {
		t.Fatalf("ambiguous: %+v %q %v", draft.Items, question, err)
	}
	clarify := Interpretation{Action: "receive_stock", EditType: "update", Fields: map[string]string{}, Items: []ItemEdit{{Material: "CAB3", Quantity: 0, Operation: "set"}}}
	draft, question, err = ApplyInterpretation(draft, clarify, state)
	if err != nil || question != "" || len(draft.Items) != 1 || draft.Items[0].SKU != "CAB3" || draft.Items[0].Quantity != 5 {
		t.Fatalf("clarified: %+v %q %v", draft.Items, question, err)
	}
}

func TestManualEditAndMissingQuestionSurviveRoundTrip(t *testing.T) {
	state := chatState(t)
	base := Draft{Action: "create_request", Values: map[string]string{"id": "R003", "warehouse": "default", "priority": "1"}, Items: []Item{{SKU: "ONT", Quantity: 7}}}
	encoded, err := json.Marshal(base)
	if err != nil {
		t.Fatal(err)
	}
	var restored Draft
	if err := json.Unmarshal(encoded, &restored); err != nil {
		t.Fatal(err)
	}
	parsed := Interpretation{Action: "create_request", EditType: "update", Fields: map[string]string{"priority": "высокий"}, Items: []ItemEdit{{Material: "CORD", Quantity: 5, Operation: "add"}}}
	draft, question, err := ApplyInterpretation(restored, parsed, state)
	if err != nil || question != "" || draft.Values["priority"] != "1" || draft.Items[0].Quantity != 7 || len(draft.Items) != 2 {
		t.Fatalf("manual: %+v %q %v", draft, question, err)
	}
	missing := Draft{Action: "create_request", Values: map[string]string{"id": "R004"}}
	parsed = Interpretation{Action: "create_request", EditType: "update", Fields: map[string]string{}, Items: []ItemEdit{{Material: "кабелей", Quantity: 5, Operation: "add"}}}
	_, question, err = ApplyInterpretation(missing, parsed, state)
	if err != nil || !strings.Contains(question, "Какой материал") {
		t.Fatalf("question: %q %v", question, err)
	}
}

func TestNewActionFromOpenDraft(t *testing.T) {
	if Command("Открой заявку R002") != "get_request" {
		t.Fatal("full command must start another card")
	}
	state := chatState(t)
	parsed := Interpretation{Action: "get_request", EditType: "new", Fields: map[string]string{"request": "R002"}, Items: []ItemEdit{}}
	draft, question, err := ApplyInterpretation(Draft{}, parsed, state)
	if err != nil || question != "" || draft.Action != "get_request" || draft.Values["request"] != "R002" {
		t.Fatalf("new: %+v %q %v", draft, question, err)
	}
}

func TestModelFieldAliasesDoNotRejectDraft(t *testing.T) {
	state := chatState(t)
	parsed := Interpretation{Action: "get_request", EditType: "new", Fields: map[string]string{"requestId": "R002", "unused": "ignored"}}
	draft, question, err := ApplyInterpretation(Draft{}, parsed, state)
	if err != nil || question != "" || draft.Values["request"] != "R002" {
		t.Fatalf("aliases: %+v %q %v", draft, question, err)
	}
}

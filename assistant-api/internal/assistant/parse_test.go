package assistant

import (
	"testing"
	"time"
)

func TestPrefillAndValidateRequest(t *testing.T) {
	action, _ := Find("create_request")
	state := Snapshot{
		Version: "7", DatasetID: "data",
		Warehouses: []Entry{{ID: "N", Name: "Северный склад"}},
		Materials:  []Entry{{SKU: "ONT", Name: "Терминал"}, {SKU: "CORD", Name: "Патч-корд"}},
	}
	draft := Prefill(action, Input{Text: "Создай заявку R105 на Северный склад. Нужно 4 онта и 10 патч-кордов."}, state, time.Now())
	if draft.Values["id"] != "R105" || draft.Values["warehouse"] != "N" || len(draft.Items) != 2 ||
		draft.Items[0].SKU != "ONT" || draft.Items[0].Quantity != 4 || draft.Items[1].SKU != "CORD" || draft.Items[1].Quantity != 10 {
		t.Fatalf("unexpected draft: %+v", draft)
	}
	if err := Validate(action, draft, nil); err == nil {
		t.Fatal("missing priority did not block execution")
	}
	draft.Values["priority"] = "1"
	if err := Validate(action, draft, nil); err != nil {
		t.Fatal(err)
	}
}

func TestPastedRequestAndFollowUp(t *testing.T) {
	action, _ := Find("create_request")
	state := Snapshot{
		Version: "7", DatasetID: "data",
		Warehouses: []Entry{{ID: "A", Name: "Основной склад"}},
		Materials:  []Entry{{SKU: "ONT", Name: "Терминал"}},
	}
	now := time.Now()
	text := "**Создать заявку с номером R32 Склад основной, матреиал OND 1 штука, приоритет высокий** &#x20;"
	draft := Prefill(action, Input{Text: text}, state, now)
	if draft.Values["id"] != "R32" || draft.Values["warehouse"] != "A" || draft.Values["priority"] != "1" {
		t.Fatalf("unexpected values: %#v", draft.Values)
	}
	if len(draft.Items) != 1 || draft.Items[0].Quantity != 1 || draft.Items[0].Unresolved != "OND" ||
		draft.Items[0].SKU != "" || len(draft.Items[0].Suggestions) != 1 || draft.Items[0].Suggestions[0] != "ONT" {
		t.Fatalf("unexpected suggestion: %#v", draft.Items)
	}
	if err := Validate(action, draft, nil); err == nil {
		t.Fatal("unresolved material may be submitted")
	}

	followUp := "материал ONT, количество 2"
	change := Prefill(action, Input{Text: followUp}, state, now)
	draft = ContinueDraft(draft, change, followUp)
	if len(draft.Items) != 1 || draft.Items[0].SKU != "ONT" || draft.Items[0].Quantity != 2 || draft.Items[0].Unresolved != "" ||
		draft.Values["id"] != "R32" || draft.Values["warehouse"] != "A" {
		t.Fatalf("unexpected continued draft: %#v", draft)
	}
	followUp = "приоритет средний"
	draft = ContinueDraft(draft, Prefill(action, Input{Text: followUp}, state, now), followUp)
	if draft.Values["priority"] != "2" {
		t.Fatalf("priority was not updated: %#v", draft.Values)
	}
	if err := Validate(action, draft, nil); err != nil {
		t.Fatal(err)
	}
}

func TestUnknownItemNameWithUnitsBeforeQuantity(t *testing.T) {
	action, _ := Find("create_request")
	now := time.Now()
	original := Draft{Action: action.ID, Values: map[string]string{"id": "R32", "priority": "2"}}
	state := Snapshot{}
	followup := "мтыериал ONT, штуки 2"
	update := Prefill(action, Input{Text: followup}, state, now)
	result := ContinueDraft(original, update, followup)
	if len(result.Items) != 1 || result.Items[0].Quantity != 2 || result.Items[0].Unresolved != "ONT" {
		t.Fatalf("unexpected material draft: %#v", result.Items)
	}
	withRegistry := Snapshot{Materials: []Entry{{SKU: "ONT", Name: "Терминал"}}}
	update = Prefill(action, Input{Text: "материал ONT, штуки 2"}, withRegistry, now)
	result = ContinueDraft(result, update, "материал ONT, штуки 2")
	if len(result.Items) != 1 || result.Items[0].Quantity != 2 || result.Items[0].SKU != "ONT" || result.Items[0].Unresolved != "" {
		t.Fatalf("material did not resolve: %#v", result.Items)
	}
}

func TestMaterialFollowUpsWithCommaAndUnitAbbreviations(t *testing.T) {
	action, _ := Find("create_request")
	state := Snapshot{Version: "7", DatasetID: "data", Materials: []Entry{
		{SKU: "ONT", Name: "Терминал"}, {SKU: "CORD", Name: "Патч-корд"},
	}}
	now := time.Now()

	for _, tc := range []struct {
		text string
		base []Item
		want []Item
	}{
		{"материал OJAF, 2 штуа", nil, []Item{{Quantity: 2, Unresolved: "OJAF"}}},
		{"ONT, 2", []Item{{Unresolved: "OJAF", Quantity: 1}}, []Item{{SKU: "ONT", Quantity: 2}}},
		{"Добавь материал ONT, кол 2", []Item{{Unresolved: "OJAF", Quantity: 1}}, []Item{{Unresolved: "OJAF", Quantity: 1}, {SKU: "ONT", Quantity: 2}}},
		{"Добавь материал ONT, кол. 2", []Item{{SKU: "CORD", Quantity: 3}}, []Item{{SKU: "CORD", Quantity: 3}, {SKU: "ONT", Quantity: 2}}},
		{"ONT, 2, CORD, 5", nil, []Item{{SKU: "ONT", Quantity: 2}, {SKU: "CORD", Quantity: 5}}},
		{"Добавь ещё ONT, 2 и CORD, 5", []Item{{Unresolved: "OJAF", Quantity: 1}, {SKU: "ONT", Quantity: 3}}, []Item{{Unresolved: "OJAF", Quantity: 1}, {SKU: "ONT", Quantity: 5}, {SKU: "CORD", Quantity: 5}}},
		{"добавь ещё 2 штуки ONT и 5 патч-кордов", []Item{{SKU: "ONT", Quantity: 3}}, []Item{{SKU: "ONT", Quantity: 5}, {SKU: "CORD", Quantity: 5}}},
		{"ещё CORD, 5", []Item{{Unresolved: "OJAF", Quantity: 1}}, []Item{{Unresolved: "OJAF", Quantity: 1}, {SKU: "CORD", Quantity: 5}}},
		{"плюс 2 штуки", []Item{{SKU: "ONT", Quantity: 3}}, []Item{{SKU: "ONT", Quantity: 5}}},
		{"Добавь товары: терминал, 2, патч-корд, 5", nil, []Item{{SKU: "ONT", Quantity: 2}, {SKU: "CORD", Quantity: 5}}},
		{"2 штуа", []Item{{SKU: "ONT", Quantity: 5}}, []Item{{SKU: "ONT", Quantity: 2}}},
	} {
		t.Run(tc.text, func(t *testing.T) {
			base := Draft{Action: action.ID, Values: map[string]string{"id": "R32", "priority": "1"}, Items: tc.base}
			change := Prefill(action, Input{Text: tc.text}, state, now)
			result := ContinueDraft(base, change, tc.text)
			if result.Values["id"] != "R32" || result.Values["priority"] != "1" || len(result.Items) != len(tc.want) {
				t.Fatalf("unexpected draft: %+v", result)
			}
			for index, want := range tc.want {
				got := result.Items[index]
				if got.SKU != want.SKU || got.Unresolved != want.Unresolved || got.Quantity != want.Quantity {
					t.Fatalf("position %d: %+v, want %+v", index, got, want)
				}
			}
		})
	}
}

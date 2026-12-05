package assistant

import (
	"context"
	"encoding/json"
	"reflect"
	"testing"
	"time"
)

func TestCatalogCommandsRouteWithoutEmbeddings(t *testing.T) {
	router := Router{}
	for _, action := range Catalog {
		for _, command := range append([]string{action.Label}, action.Examples...) {
			got, choices, err := router.Match(context.Background(), "Пожалуйста, "+command)
			if err != nil || got != action.ID || len(choices) != 0 {
				t.Errorf("%q: got %q %v %v, want %q", command, got, choices, err, action.ID)
			}
		}
	}
	for _, phrase := range []string{"Добавь ещё ONT, 2 и CORD, 5", "ONT, 2", "приоритет высокий"} {
		if got := Command(phrase); got != "" {
			t.Errorf("%q should continue a draft, got %q", phrase, got)
		}
	}
}

func TestSeasonalPurchasePrefill(t *testing.T) {
	action, _ := Find("plan_seasonal_purchase")
	state := Snapshot{Warehouses: []Entry{{ID: "default", Name: "Основной склад"}}}
	draft := Prefill(action, Input{Text: "Рассчитай сезонную закупку с 2027-01"}, state, time.Date(2026, 12, 5, 0, 0, 0, 0, time.UTC))
	if draft.Values["warehouse"] != "default" || draft.Values["from"] != "2027-01" ||
		draft.Values["months"] != "3" || draft.Values["safetyPercent"] != "15" {
		t.Fatalf("unexpected forecast fields: %+v", draft.Values)
	}
	if err := Validate(action, draft, nil); err != nil {
		t.Fatal(err)
	}
}

func TestCommandsPrefillDispatcherFields(t *testing.T) {
	state := Snapshot{
		Warehouses: []Entry{{ID: "default", Name: "Основной склад"}, {ID: "N", Name: "Северный склад"}},
		Materials:  []Entry{{SKU: "SKU001", Name: "Кабель"}, {SKU: "ONT", Name: "Терминал"}},
	}
	if err := json.Unmarshal([]byte(`[{"id":"R001"},{"id":"R002"}]`), &state.Requests); err != nil {
		t.Fatal(err)
	}
	now := time.Now()
	for _, tc := range []struct {
		text   string
		action string
		values map[string]string
		items  []Item
	}{
		{"Открыть заявку R002", "get_request", map[string]string{"request": "R002"}, nil},
		{"показать дефициы по заявке R002", "shortages", map[string]string{"request": "R002"}, nil},
		{"показать дефициты", "shortages", map[string]string{"request": ""}, nil},
		{"отменить заявку R001", "cancel_request", map[string]string{"request": "R001"}, nil},
		{"выполнить заявку R001", "complete_request", map[string]string{"request": "R001"}, nil},
		{"Показать остатки на основном складе", "list_stock", map[string]string{"warehouse": "default", "material": ""}, nil},
		{"Показать остатки на основном складе материала SKU001", "list_stock", map[string]string{"warehouse": "default", "material": "SKU001"}, nil},
		{"Создать склад тест", "create_warehouse", map[string]string{"name": "тест"}, nil},
		{"Пополнить остаток на основном складе материал SKU001 2 штуки", "receive_stock", map[string]string{"warehouse": "default"}, []Item{{SKU: "SKU001", Quantity: 2}}},
		{"Создать заявку R032 на основном складе материал SKU001 2 штуки приоритет высокий", "create_request", map[string]string{"id": "R032", "warehouse": "default", "priority": "1"}, []Item{{SKU: "SKU001", Quantity: 2}}},
		{"Изменить остаток материала SKU001 на основном складе до 0", "set_stock", map[string]string{"warehouse": "default", "material": "SKU001", "quantity": "0"}, nil},
		{"Добавить маршрут с основного склада на северный склад 50 копеек 30 минут", "add_route", map[string]string{"from": "default", "to": "N", "cost": "50", "duration": "30"}, nil},
		{"Переименовать материал SKU001 на «Кабель связи»", "rename_material", map[string]string{"material": "SKU001", "name": "Кабель связи"}, nil},
		{"Принять перевозку SHP-XYZ-1", "receive_shipment", map[string]string{"shipment": "SHP-XYZ-1"}, nil},
	} {
		t.Run(tc.text, func(t *testing.T) {
			id := Command(tc.text)
			if id != tc.action {
				t.Fatalf("action = %q, want %q", id, tc.action)
			}
			action, _ := Find(id)
			draft := Prefill(action, Input{Text: tc.text}, state, now)
			for key, value := range tc.values {
				if got := draft.Values[key]; got != value {
					t.Errorf("%s = %q, want %q", key, got, value)
				}
			}
			if !reflect.DeepEqual(draft.Items, tc.items) {
				t.Errorf("items = %+v, want %+v", draft.Items, tc.items)
			}
		})
	}
}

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

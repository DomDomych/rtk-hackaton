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

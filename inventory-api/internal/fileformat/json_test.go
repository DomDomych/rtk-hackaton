package fileformat

import (
	"encoding/json"
	"fmt"
	"testing"
)

func TestParseRejectsInvalidImport(t *testing.T) {
	for name, input := range map[string]string{
		"duplicate key":    `{"stock":{"A":0,"A":2},"requests":[]}`,
		"field casing":     `{"Stock":{"A":0},"requests":[]}`,
		"duplicate id":     `{"stock":{},"requests":[{"id":"R1","priority":1,"items":{"A":1}},{"id":"R1","priority":2,"items":{"A":1}}]}`,
		"null stock":       `{"stock":{"A":null},"requests":[]}`,
		"missing stock":    `{"requests":[]}`,
		"negative stock":   `{"stock":{"A":-1},"requests":[]}`,
		"fractional stock": `{"stock":{"A":0.5},"requests":[]}`,
		"invalid priority": `{"stock":{},"requests":[{"id":"R1","priority":4,"items":{"A":1}}]}`,
		"zero request":     `{"stock":{},"requests":[{"id":"R1","priority":1,"items":{"A":0}}]}`,
		"trailing JSON":    `{"stock":{},"requests":[]} {}`,
	} {
		t.Run(name, func(t *testing.T) {
			if _, err := Parse([]byte(input)); err == nil {
				t.Fatal("invalid import accepted")
			}
		})
	}
}

func TestImportLimits(t *testing.T) {
	for _, tc := range []struct {
		name      string
		requests  int
		materials int
		items     int
		valid     bool
	}{
		{"maximum", 500, 100, 20, true},
		{"request count", 501, 100, 20, false},
		{"material count", 500, 101, 20, false},
		{"positions per request", 500, 100, 21, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			data := input{Stock: make(map[string]json.RawMessage), Requests: make([]request, 0, tc.requests)}
			items := make(map[string]json.RawMessage)
			for i := range tc.materials {
				sku := fmt.Sprintf("M%03d", i)
				data.Stock[sku] = json.RawMessage("10")
				if i < tc.items {
					items[sku] = json.RawMessage("1")
				}
			}
			for i := range tc.requests {
				data.Requests = append(data.Requests, request{ID: fmt.Sprintf("R%d", i+1), Priority: i%3 + 1, Items: items})
			}
			raw, err := json.Marshal(data)
			if err != nil {
				t.Fatal(err)
			}
			result, err := Parse(raw)
			if (err == nil) != tc.valid {
				t.Fatalf("unexpected validation result: %v", err)
			}
			if !tc.valid {
				return
			}
			for sku, free := range result.Free {
				if free < 0 {
					t.Fatalf("negative free stock for %s: %d", sku, free)
				}
			}
		})
	}
}

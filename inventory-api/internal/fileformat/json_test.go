package fileformat

import "testing"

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

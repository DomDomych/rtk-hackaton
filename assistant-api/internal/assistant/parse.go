package assistant

import (
	"context"
	"encoding/json"
	"fmt"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"
	"unicode"
)

type Encoder interface {
	Encode(context.Context, []string) ([][]float64, error)
}

type Router struct {
	Encoder Encoder
	mu      sync.Mutex
	vectors [][]float64
}

func (r *Router) Match(ctx context.Context, text string) (string, []string, error) {
	r.mu.Lock()
	examples := make([]string, 0)
	ids := make([]string, 0)
	for _, action := range Catalog {
		for _, phrase := range action.Examples {
			examples = append(examples, "query: "+phrase)
			ids = append(ids, action.ID)
		}
	}
	if r.vectors == nil {
		vec, err := r.Encoder.Encode(ctx, examples)
		if err != nil {
			r.mu.Unlock()
			return "", nil, err
		}
		r.vectors = vec
	}
	vectors := r.vectors
	r.mu.Unlock()

	query, err := r.Encoder.Encode(ctx, []string{"query: " + text})
	if err != nil {
		return "", nil, err
	}
	if len(query) != 1 || len(vectors) != len(ids) {
		return "", nil, fmt.Errorf("invalid embedding response")
	}
	scores := make(map[string]float64)
	for i, v := range vectors {
		if len(v) != len(query[0]) || len(v) == 0 {
			return "", nil, fmt.Errorf("invalid embedding dimensions")
		}
		var score float64
		for j := range v {
			score += v[j] * query[0][j]
		}
		id := ids[i]
		if current, ok := scores[id]; !ok || score > current {
			scores[id] = score
		}
	}
	normalized := normalize(text)
	ranked := make([]string, 0, len(Catalog))
	for _, a := range Catalog {
		ranked = append(ranked, a.ID)
		for _, example := range a.Examples {
			phrase := normalize(example)
			if normalized == phrase || strings.HasPrefix(normalized, phrase+" ") {
				scores[a.ID] += .15
				break
			}
		}
	}
	slices.SortStableFunc(ranked, func(a, b string) int {
		if scores[a] > scores[b] {
			return -1
		}
		if scores[a] < scores[b] {
			return 1
		}
		return 0
	})
	if scores[ranked[0]] < .77 || scores[ranked[0]]-scores[ranked[1]] < .025 {
		return "", ranked[:3], nil
	}
	return ranked[0], nil, nil
}

type Entry struct {
	ID   string `json:"id"`
	SKU  string `json:"sku"`
	Name string `json:"name"`
}

type Snapshot struct {
	DatasetID  string  `json:"datasetId"`
	Version    string  `json:"version"`
	Warehouses []Entry `json:"warehouses"`
	Materials  []Entry `json:"materials"`
	Requests   []struct {
		ID        string            `json:"id"`
		Warehouse string            `json:"warehouseId"`
		Status    string            `json:"status"`
		CreatedAt *time.Time        `json:"createdAt"`
		Priority  int               `json:"priority"`
		Shortages []json.RawMessage `json:"shortages"`
		Items     []struct {
			SKU string `json:"sku"`
		} `json:"items"`
	} `json:"requests"`
	Stock []struct {
		Warehouse string `json:"warehouseId"`
		SKU       string `json:"sku"`
		Free      int64  `json:"free"`
		OnHand    int64  `json:"onHand"`
		Reserved  int64  `json:"reserved"`
		Held      int64  `json:"held"`
	} `json:"stock"`
}

var (
	word            = regexp.MustCompile(`[\p{L}\p{N}_-]+`)
	identifier      = regexp.MustCompile(`(?i)\b[A-Z][A-Z0-9_-]*[0-9][A-Z0-9_-]*\b`)
	amountItem      = regexp.MustCompile(`(?i)(?:^|[\s,])([0-9]+)\s+([\p{L}][\p{L}\p{N}_-]*(?:[ \t]+[\p{L}][\p{L}\p{N}_-]*){0,3})`)
	priorityPattern = regexp.MustCompile(`(?i)приоритет[ :№-]*([123])(?:\D|$)`)
	quantityPattern = regexp.MustCompile(`(?i)(?:остаток|количество|до|=)[ :№-]*([0-9]+)(?:\D|$)`)
	routeCost       = regexp.MustCompile(`(?i)([0-9]+)\s*коп`)
	routeDuration   = regexp.MustCompile(`(?i)([0-9]+)\s*мин`)
	datePattern     = regexp.MustCompile(`(?:[0-9]{4}-[0-9]{2}-[0-9]{2}|[0-9]{1,2}\.[0-9]{1,2}\.[0-9]{4})`)
	quoted          = regexp.MustCompile(`[«"]([^»"]+)[»"]`)
)

func normalize(s string) string {
	return strings.Join(word.FindAllString(strings.ReplaceAll(strings.ToLower(s), "ё", "е"), -1), " ")
}

func mentioned(text string, options []Entry, aliases map[string]string) []string {
	text = " " + normalize(text) + " "
	matches := make(map[string]int)
	first := make([]string, 0)
	for _, option := range options {
		code := option.ID
		if code == "" {
			code = option.SKU
		}
		position := -1
		for _, name := range []string{code, option.Name} {
			value := normalize(name)
			if value == "" {
				continue
			}
			at := strings.Index(text, " "+value+" ")
			if at >= 0 && (position < 0 || at < position) {
				position = at
			}
		}
		for alias, sku := range aliases {
			if !strings.EqualFold(sku, code) {
				continue
			}
			at := strings.Index(text, " "+normalize(alias)+" ")
			if at >= 0 && (position < 0 || at < position) {
				position = at
			}
		}
		if position >= 0 {
			matches[code] = position
			first = append(first, code)
		}
	}
	slices.SortStableFunc(first, func(a, b string) int { return matches[a] - matches[b] })
	return first
}

var nounName = regexp.MustCompile(`(?i)^(?:создай|добавь|заведи|зарегистрируй) +(?:новый +)?(?:склад|материал) +([^.,!?]+)`)

var aliases = map[string]string{"онт": "ONT", "онта": "ONT", "онты": "ONT", "патч корд": "CORD", "патч кордов": "CORD", "патч-корд": "CORD", "патч-кордов": "CORD", "адаптеров": "ADAPTER", "адаптера": "ADAPTER"}

func putOnly(values map[string]string, key string, found []string) {
	if len(found) == 1 {
		values[key] = found[0]
	}
}

func setCapture(values map[string]string, key string, pattern *regexp.Regexp, text string) {
	if match := pattern.FindStringSubmatch(text); len(match) > 1 {
		values[key] = match[1]
	}
}

func Prefill(a Action, input Input, state Snapshot, now time.Time) Draft {
	values := map[string]string{}
	text := input.Text
	stock := mentioned(text, state.Warehouses, nil)
	parts := mentioned(text, state.Materials, aliases)
	requests := make([]Entry, 0, len(state.Requests))
	for _, r := range state.Requests {
		requests = append(requests, Entry{ID: r.ID})
	}
	putOnly(values, "request", mentioned(text, requests, nil))
	putOnly(values, "warehouse", stock)
	putOnly(values, "material", parts)
	if a.ID == "add_stock" && len(parts) == 1 {
		for _, m := range state.Materials {
			if m.SKU == parts[0] {
				values["name"] = m.Name
			}
		}
	}
	if a.ID == "create_request" {
		if ids := identifier.FindAllString(text, -1); len(ids) == 1 {
			values["id"] = ids[0]
		}
	}
	if len(stock) == 2 && strings.Contains(text, " из ") && strings.Contains(text, " в ") {
		values["from"], values["to"] = stock[0], stock[1]
	}
	if a.ID == "rename_material" || a.ID == "create_material" || a.ID == "create_warehouse" || a.ID == "add_stock" {
		setCapture(values, "name", quoted, text)
		if values["name"] == "" && (a.ID == "create_material" || a.ID == "create_warehouse") {
			setCapture(values, "name", nounName, text)
		}
	}
	setCapture(values, "priority", priorityPattern, text)
	setCapture(values, "quantity", quantityPattern, text)
	setCapture(values, "cost", routeCost, text)
	setCapture(values, "duration", routeDuration, text)
	lower := strings.ToLower(text)
	for _, pair := range [][2]string{{"в резерве", "reserved"}, {"ожида", "waiting"}, {"в пути", "waiting_delivery"}, {"отменен", "cancelled"}, {"выполнен", "completed"}} {
		if strings.Contains(lower, pair[0]) {
			values["status"] = pair[1]
			break
		}
	}
	if a.ID == "list_requests" {
		prefillDates(values, text, now)
	}
	draft := Draft{a.ID, state.Version, state.DatasetID, values, nil}
	if a.ID == "create_request" || a.ID == "receive_stock" {
		draft.Items = extractItems(text, state.Materials)
	}
	for key, val := range input.Values {
		values[key] = strings.TrimSpace(val)
	}
	if len(input.Items) > 0 {
		draft.Items = input.Items
	}
	return draft
}

func extractItems(text string, materials []Entry) []Item {
	items := []Item{}
	for _, match := range amountItem.FindAllStringSubmatch(text, -1) {
		number, err := strconv.ParseInt(match[1], 10, 64)
		if err != nil || number <= 0 {
			continue
		}
		name := strings.TrimSpace(strings.TrimFunc(match[2], unicode.IsPunct))
		if _, _, ok := strings.Cut(strings.ToLower(name), "приоритет"); ok {
			continue
		}
		matchIDs := mentioned(name, materials, aliases)
		if len(matchIDs) == 1 {
			items = append(items, Item{SKU: matchIDs[0], Quantity: number})
		}
	}
	return items
}

func prefillDates(values map[string]string, text string, now time.Time) {
	lower := strings.ToLower(text)
	if strings.Contains(lower, "сегодня") {
		values["start"] = now.Format(time.DateOnly)
		values["end"] = values["start"]
	} else if strings.Contains(lower, "недел") {
		values["start"] = now.AddDate(0, 0, -((int(now.Weekday()) + 6) % 7)).Format(time.DateOnly)
		values["end"] = now.Format(time.DateOnly)
	}
	dates := datePattern.FindAllString(text, 2)
	for i, day := range dates {
		layout := time.DateOnly
		if strings.Contains(day, ".") {
			layout = "2.1.2006"
		}
		if parsed, err := time.Parse(layout, day); err == nil {
			if i == 0 {
				values["start"] = parsed.Format(time.DateOnly)
				values["end"] = values["start"]
			} else {
				values["end"] = parsed.Format(time.DateOnly)
			}
		}
	}
}

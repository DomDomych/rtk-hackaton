package assistant

import (
	"context"
	"encoding/json"
	"fmt"
	"html"
	"math"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"
)

type Encoder interface {
	Encode(context.Context, []string) ([][]float64, error)
}

type Router struct {
	Encoder Encoder
	mu      sync.Mutex
	vectors [][]float64
}

func Command(text string) string {
	normalized := " " + normalize(html.UnescapeString(text)) + " "
	normalized = strings.ReplaceAll(normalized, " дефициы ", " дефициты ")
	normalized = strings.TrimPrefix(normalized, " пожалуйста")
	id, length := "", 0
	for _, action := range Catalog {
		for _, example := range append([]string{action.Label}, action.Examples...) {
			phrase := " " + normalize(example) + " "
			if len(phrase) > length && strings.HasPrefix(normalized, phrase) {
				id, length = action.ID, len(phrase)
			}
		}
	}
	return id
}

func (r *Router) Match(ctx context.Context, text string) (string, []string, error) {
	if id := Command(text); id != "" {
		return id, nil, nil
	}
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
	ranked := make([]string, 0, len(Catalog))
	for _, a := range Catalog {
		ranked = append(ranked, a.ID)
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
			SKU      string `json:"sku"`
			Quantity int64  `json:"quantity"`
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

const itemUnits = `(?:шт(?:уки?|ук|ука|уа|уак)?|ед(?:иниц[аы]?)?)`
const quantityLabel = `(?:количество|кол(?:-?во)?\.?|штуки|штук|штука|шт\.?)`

var (
	word             = regexp.MustCompile(`[\p{L}\p{N}_-]+`)
	identifier       = regexp.MustCompile(`(?i)\b[A-Z][A-Z0-9_-]*[0-9][A-Z0-9_-]*\b`)
	itemParts        = regexp.MustCompile(`(?i)[,.!?;\n]+|[ \t]+(?:и|а также)[ \t]+`)
	itemAddPrefix    = regexp.MustCompile(`(?i)^\s*(?:(?:пожалуйста\s+)?(?:добавь(?:те)?|добавить|плюс|ещ[её])(?:\s+|:\s*|$))+`)
	amountBefore     = regexp.MustCompile(`(?i)(?:^|\s)([0-9]+)\s+(?:` + itemUnits + `\s+)?([\p{L}][\p{L}\p{N}_-]*(?:[ \t]+[\p{L}][\p{L}\p{N}_-]*){0,3})$`)
	amountAfter      = regexp.MustCompile(`(?i)([\p{L}][\p{L}\p{N}_-]*(?:[ \t]+[\p{L}][\p{L}\p{N}_-]*){0,4}?)\s+(?:` + quantityLabel + `[ :№=]+)?([0-9]+)(?:\s+` + itemUnits + `)?$`)
	materialPrefix   = regexp.MustCompile(`(?i)^(?:.*\s)?(?:материал(?:ы|а|ов)?|матреиал|мтыериал|товар(?:ы|а|ов)?|позици[яию]|замени[ть]? на|нужно)[ :]+(?:ещ[её]\s+)?`)
	priorityPattern  = regexp.MustCompile(`(?i)приоритет[ :№-]+([123]|высок[\p{L}]*|средн[\p{L}]*|низк[\p{L}]*)(?:[\s,.!?:;]|$)`)
	quantityPattern  = regexp.MustCompile(`(?i)(?:^|[\s,])(?:остаток|до|` + quantityLabel + `)[ :№=]*([0-9]+)(?:\D|$)|=([0-9]+)(?:\D|$)`)
	unitsQuantity    = regexp.MustCompile(`(?i)(?:^|\s)([0-9]+)\s*` + itemUnits + `(?:\s|[,.!?;]|$)`)
	onlyQuantity     = regexp.MustCompile(`(?i)^(?:` + quantityLabel + `[ :№=]*)?([0-9]+)\s*` + itemUnits + `?\.?$`)
	explicitNumber   = regexp.MustCompile(`(?i)номер(?:ом)?[ :№-]*([A-Z][A-Z0-9_-]*[0-9][A-Z0-9_-]*)`)
	requestAfterNoun = regexp.MustCompile(`(?i)заявку[ :№#]+([a-z][a-z0-9_-]*[0-9][a-z0-9_-]*)\b`)
	routeCost        = regexp.MustCompile(`(?i)(?:^|[\s:])([0-9]+)\s*коп`)
	routeDuration    = regexp.MustCompile(`(?i)(?:^|[\s:])([0-9]+)\s*мин`)
	datePattern      = regexp.MustCompile(`(?:[0-9]{4}-[0-9]{2}-[0-9]{2}|[0-9]{1,2}\.[0-9]{1,2}\.[0-9]{4})`)
	quoted           = regexp.MustCompile(`[«"]([^»"]+)[»"]`)
	routeSeparator   = regexp.MustCompile(`(?i)\s+(?:в|на|до)\s+|\s*→\s*|\s*->\s*`)
	newRoute         = regexp.MustCompile(`(?i)\s+(?:новый маршрут|новое направление)\s+`)
	shipmentRef      = regexp.MustCompile(`(?i)(?:перевозк[уыи]|груз|парти[юи])\s*(?:с номером\s+|[№:#]\s*)?([a-z0-9][a-z0-9_-]*)`)
	planRef          = regexp.MustCompile(`(?i)(?:план(?:у|ом)?)\s*(?:с номером\s+|[№:#]\s*)?([a-z0-9][a-z0-9_-]*)`)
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

var nounName = regexp.MustCompile(`(?i)(?:^|\s)(?:создай(?:те)?|создать|добавь(?:те)?|добавить|заведи|зарегистрируй)\s+(?:новый\s+)?(?:склад|материал)(?:\s+в реестр(?:е)?)?(?:\s+с (?:названием|именем))?[ :]+(.+?)\s*[.!?]*$`)
var renamedName = regexp.MustCompile(`(?i)\s+(?:на|новое название)[ :]+(.+?)\s*[.!?]*$`)
var requestReference = regexp.MustCompile(`(?i)(?:заявк[аиуе]|по)\s*[№:#]?\s*(R[0-9]+)\b`)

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
	text := strings.TrimSpace(strings.NewReplacer("**", "", "`", "").Replace(html.UnescapeString(input.Text)))
	stock := mentionedWarehouses(text, state.Warehouses)
	parts := mentioned(text, state.Materials, aliases)
	requests := make([]Entry, 0, len(state.Requests))
	for _, r := range state.Requests {
		requests = append(requests, Entry{ID: r.ID})
	}
	putOnly(values, "request", mentioned(text, requests, nil))
	if values["request"] == "" && (a.ID == "get_request" || a.ID == "shortages" || a.ID == "list_shipments") {
		setCapture(values, "request", requestReference, text)
		values["request"] = strings.ToUpper(values["request"])
	}
	putOnly(values, "warehouse", stock)
	if a.ID == "plan_seasonal_purchase" {
		if values["warehouse"] == "" && len(state.Warehouses) == 1 {
			values["warehouse"] = state.Warehouses[0].ID
		}
		values["from"] = now.Format("2006-01")
		values["months"] = "3"
		values["safetyPercent"] = "15"
		if month := regexp.MustCompile(`\b20[0-9]{2}-(?:0[1-9]|1[0-2])\b`).FindString(text); month != "" {
			values["from"] = month
		}
		if strings.Contains(strings.ToLower(text), "на месяц") {
			values["months"] = "1"
		}
	}
	putOnly(values, "material", parts)
	if a.ID == "add_stock" && len(parts) == 1 {
		for _, m := range state.Materials {
			if m.SKU == parts[0] {
				values["name"] = m.Name
			}
		}
	}
	if a.ID == "create_request" {
		setCapture(values, "id", explicitNumber, text)
		if values["id"] == "" {
			setCapture(values, "id", requestAfterNoun, text)
		}
		if values["id"] == "" {
			if ids := identifier.FindAllString(text, -1); len(ids) == 1 {
				values["id"] = ids[0]
			}
		}
	}
	switch a.ID {
	case "add_route", "edit_route", "delete_route":
		segments := newRoute.Split(text, 2)
		values["from"], values["to"] = routeWarehouses(segments[0], state.Warehouses)
		if a.ID == "edit_route" && len(segments) == 2 {
			values["newFrom"], values["newTo"] = routeWarehouses(segments[1], state.Warehouses)
		}
	case "receive_shipment":
		setCapture(values, "shipment", shipmentRef, text)
	case "dispatch_plan":
		setCapture(values, "plan", planRef, text)
	}
	if a.ID == "rename_material" || a.ID == "create_material" || a.ID == "create_warehouse" || a.ID == "add_stock" {
		setCapture(values, "name", quoted, text)
		if values["name"] == "" && (a.ID == "create_material" || a.ID == "create_warehouse") {
			setCapture(values, "name", nounName, text)
			if a.ID == "create_material" {
				values["name"] = strings.TrimSuffix(values["name"], " в реестре")
				if strings.EqualFold(values["name"], "в реестре") || strings.EqualFold(values["name"], "в реестр") {
					values["name"] = ""
				}
			}
		}
		if a.ID == "rename_material" {
			if match := renamedName.FindStringSubmatch(text); len(match) > 0 {
				values["name"] = strings.Trim(match[1], `«»"`)
			}
		}
	}
	setCapture(values, "priority", priorityPattern, text)
	priority := strings.ToLower(values["priority"])
	if priority == "" && !strings.Contains(normalize(text), " ") {
		priority = normalize(text)
	}
	switch value := priority; {
	case strings.HasPrefix(value, "высок"):
		values["priority"] = "1"
	case strings.HasPrefix(value, "средн"):
		values["priority"] = "2"
	case strings.HasPrefix(value, "низк"):
		values["priority"] = "3"
	}
	if match := quantityPattern.FindStringSubmatch(text); len(match) > 0 {
		values["quantity"] = match[1] + match[2]
	}
	if values["quantity"] == "" {
		setCapture(values, "quantity", unitsQuantity, text)
	}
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
		if len(draft.Items) == 1 && draft.Items[0].Quantity == 0 {
			draft.Items[0].Quantity, _ = strconv.ParseInt(values["quantity"], 10, 64)
		}
	}
	if a.ID == "add_stock" || a.ID == "set_stock" {
		if extracted := extractItems(text, state.Materials); len(extracted) == 1 {
			item := extracted[0]
			if values["quantity"] == "" && item.Quantity > 0 {
				values["quantity"] = strconv.FormatInt(item.Quantity, 10)
			}
			if a.ID == "add_stock" && values["name"] == "" {
				values["name"] = item.Unresolved
			}
		}
	}
	for key, val := range input.Values {
		values[key] = strings.TrimSpace(val)
	}
	if len(input.Items) > 0 {
		draft.Items = input.Items
	}
	return draft
}

func mentionedWarehouses(text string, options []Entry) []string {
	names := append([]Entry(nil), options...)
	for _, warehouse := range options {
		name := normalize(warehouse.Name)
		prefix, adjectival := strings.CutSuffix(name, " склад")
		if !adjectival {
			prefix, adjectival = strings.CutPrefix(name, "склад ")
		}
		if !adjectival {
			continue
		}
		for i, word := range []string{"склад", "склада", "складе", "складу", "складом"} {
			parts := strings.Fields(prefix)
			for j, part := range parts {
				if len([]rune(part)) < 4 {
					continue
				}
				switch {
				case strings.HasSuffix(part, "ой"), strings.HasSuffix(part, "ый"):
					if i > 0 {
						parts[j] = part[:len(part)-len("ый")] + []string{"", "ого", "ом", "ому", "ым"}[i]
					}
				case strings.HasSuffix(part, "ий"):
					if i > 0 {
						parts[j] = part[:len(part)-len("ий")] + []string{"", "его", "ем", "ему", "им"}[i]
					}
				}
			}
			variant := strings.Join(parts, " ")
			warehouse.Name = variant + " " + word
			names = append(names, warehouse)
			warehouse.Name = word + " " + prefix
			names = append(names, warehouse)
			if variant != prefix {
				warehouse.Name = word + " " + variant
				names = append(names, warehouse)
			}
		}
	}
	found := mentioned(text, names, nil)
	seen := make(map[string]bool)
	return slices.DeleteFunc(found, func(id string) bool {
		exists := seen[id]
		seen[id] = true
		return exists
	})
}

func routeWarehouses(text string, options []Entry) (string, string) {
	parts := routeSeparator.Split(text, -1)
	var from []string
	for _, part := range parts {
		warehouses := mentionedWarehouses(part, options)
		if len(warehouses) == 1 {
			if len(from) == 1 && from[0] != warehouses[0] {
				return from[0], warehouses[0]
			}
			from = warehouses
		}
	}
	return "", ""
}

func extractItems(text string, materials []Entry) []Item {
	var items []Item
	pending := -1
	parts := itemParts.Split(text, -1)
	for index, part := range parts {
		part = strings.TrimSpace(priorityPattern.ReplaceAllString(part, " "))
		if count := fragmentQuantity(part); count > 0 {
			if pending >= 0 {
				items[pending].Quantity = count
				pending = -1
			}
			continue
		}
		if part == "" {
			pending = -1
			continue
		}
		addition := itemAddPrefix.ReplaceAllString(part, "")
		clean := materialPrefix.ReplaceAllString(addition, "")
		hasLabel := clean != addition
		var name, quantity string
		if match := amountAfter.FindStringSubmatch(clean); len(match) > 0 {
			name, quantity = match[1], match[2]
		} else if match := amountBefore.FindStringSubmatch(clean); len(match) > 0 {
			name, quantity = match[2], match[1]
		} else if hasLabel || (index+1 < len(parts) && fragmentQuantity(parts[index+1]) > 0 && (isSKU(clean) || len(mentioned(clean, materials, aliases)) == 1)) {
			name = clean
		} else {
			continue
		}
		var count int64
		if quantity != "" {
			n, err := strconv.ParseInt(quantity, 10, 64)
			if err != nil || n <= 0 {
				continue
			}
			count = n
		}
		name = strings.TrimSpace(name)
		if name == "" {
			continue
		}
		ids := mentioned(name, materials, aliases)
		item := Item{Quantity: count}
		if len(ids) == 1 {
			item.SKU = ids[0]
		} else if hasLabel || isSKU(name) {
			item.Unresolved = name
			item.Suggestions = similarSKUs(name, materials)
		} else {
			continue
		}
		items = append(items, item)
		pending = -1
		if count == 0 {
			pending = len(items) - 1
		}
	}
	return items
}

func fragmentQuantity(text string) int64 {
	match := onlyQuantity.FindStringSubmatch(strings.TrimSpace(text))
	if len(match) == 0 {
		return 0
	}
	count, _ := strconv.ParseInt(match[1], 10, 64)
	return count
}

func isSKU(text string) bool {
	if len(text) < 2 || len(text) > 48 {
		return false
	}
	for _, char := range text {
		if !(char >= 'A' && char <= 'Z' || char >= 'a' && char <= 'z' || char >= '0' && char <= '9' || char == '-' || char == '_') {
			return false
		}
	}
	return true
}

func similarSKUs(text string, options []Entry) []string {
	target := strings.ToUpper(strings.TrimSpace(text))
	if !isSKU(target) {
		return nil
	}
	var result []string
	for _, option := range options {
		code := strings.ToUpper(option.SKU)
		if len(target) != len(code) {
			continue
		}
		differences := 0
		for i := range code {
			if code[i] != target[i] {
				differences++
			}
		}
		if differences == 1 {
			result = append(result, option.SKU)
		}
	}
	slices.Sort(result)
	return result[:min(3, len(result))]
}

func ContinueDraft(base Draft, change Draft, text string) Draft {
	values := make(map[string]string, len(base.Values)+len(change.Values))
	for key, value := range base.Values {
		values[key] = value
	}
	for key, value := range change.Values {
		if value != "" && (key != "id" || explicitNumber.MatchString(text)) {
			values[key] = value
		}
	}
	items := slices.Clone(base.Items)
	if base.Action == "create_request" || base.Action == "receive_stock" {
		updates := change.Items
		if len(updates) == 0 && change.Values["material"] != "" {
			updates = []Item{{SKU: change.Values["material"]}}
		}
		count, _ := strconv.ParseInt(change.Values["quantity"], 10, 64)
		withoutAdd := itemAddPrefix.ReplaceAllString(text, "")
		explicitAdd := withoutAdd != text
		if direct := fragmentQuantity(withoutAdd); direct > 0 {
			count = direct
		}
		if len(updates) == 0 && len(items) == 1 && items[0].Unresolved != "" {
			candidate := strings.TrimSpace(text)
			if isSKU(candidate) && count == 0 {
				updates = []Item{{Unresolved: candidate}}
			}
		}
		if len(updates) == 0 && len(items) == 1 && count > 0 {
			updated := items[0]
			updated.Quantity = count
			updates = []Item{updated}
		}
		for _, updated := range updates {
			position := slices.IndexFunc(items, func(item Item) bool {
				if updated.SKU != "" && item.SKU == "" {
					return strings.EqualFold(item.Unresolved, updated.SKU)
				}
				return (updated.SKU != "" && item.SKU == updated.SKU) ||
					(updated.Unresolved != "" && strings.EqualFold(item.Unresolved, updated.Unresolved)) ||
					(updated.Name != "" && strings.EqualFold(item.Name, updated.Name))
			})
			if position < 0 && len(updates) == 1 && !explicitAdd {
				unknown := -1
				for i, item := range items {
					if item.Unresolved == "" {
						continue
					}
					if unknown != -1 {
						unknown = -1
						break
					}
					unknown = i
				}
				if unknown == -1 && len(items) == 1 && strings.Contains(normalize(text), "замени ") {
					unknown = 0
				}
				position = unknown
			}
			if updated.Quantity <= 0 && len(updates) == 1 && count > 0 {
				updated.Quantity = count
			}
			if position >= 0 {
				current := items[position]
				if updated.Quantity <= 0 {
					updated.Quantity = current.Quantity
				} else if explicitAdd && current.Quantity > 0 {
					if current.Quantity > math.MaxInt64-updated.Quantity {
						updated.Quantity = 0
					} else {
						updated.Quantity += current.Quantity
					}
				}
				if updated.Unresolved == current.Unresolved && len(updated.Suggestions) == 0 {
					updated.Suggestions = current.Suggestions
				}
				items[position] = updated
			} else {
				items = append(items, updated)
			}
		}
	}
	change.Values, change.Items = values, items
	return change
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

package assistant

import (
	"fmt"
	"slices"
	"strconv"
	"strings"
)

type ItemEdit struct {
	Material  string `json:"material"`
	Quantity  int64  `json:"quantity"`
	Operation string `json:"operation"`
}

type Interpretation struct {
	Action   string            `json:"action"`
	EditType string            `json:"editType"`
	Fields   map[string]string `json:"fields"`
	Items    []ItemEdit        `json:"items"`
}

func ApplyInterpretation(base Draft, parsed Interpretation, state Snapshot) (Draft, string, error) {
	actionID := base.Action
	if actionID == "" {
		actionID = parsed.Action
	}
	action, ok := Find(actionID)
	if !ok || (parsed.Action != "" && parsed.Action != actionID) {
		return base, "", fmt.Errorf("unknown or inconsistent action")
	}
	if parsed.EditType != "new" && parsed.EditType != "update" {
		return base, "", fmt.Errorf("unknown edit type")
	}
	result := base
	result.Action = actionID
	result.Version, result.DatasetID = state.Version, state.DatasetID
	result.Values = make(map[string]string, len(base.Values)+len(parsed.Fields))
	for key, value := range base.Values {
		result.Values[key] = value
	}
	for key, value := range parsed.Fields {
		if key == "requestId" || key == "id" && action.ID == "get_request" {
			key = "request"
		}
		if key == "warehouseId" {
			key = "warehouse"
		}
		if key == "sku" {
			key = "material"
		}
		if !slices.ContainsFunc(action.Fields, func(field Field) bool { return field.Key == key }) {
			continue
		}
		value = strings.TrimSpace(value)
		if key == "priority" {
			switch {
			case strings.HasPrefix(normalize(value), "высок"):
				value = "1"
			case strings.HasPrefix(normalize(value), "средн"):
				value = "2"
			case strings.HasPrefix(normalize(value), "низк"):
				value = "3"
			}
		}
		result.Values[key] = value
	}
	for _, field := range action.Fields {
		if field.Kind != "warehouse" {
			continue
		}
		key := field.Key
		if raw := result.Values[key]; raw != "" {
			matches := resolveEntries(raw, state.Warehouses)
			if len(matches) == 1 {
				result.Values[key] = matches[0]
			} else if len(matches) == 0 {
				return result, "Уточните склад «" + raw + "»", nil
			} else {
				return result, "Какой склад: " + labels(matches, state.Warehouses) + "?", nil
			}
		}
	}
	for _, field := range action.Fields {
		if field.Kind != "material" || result.Values[field.Key] == "" {
			continue
		}
		raw := result.Values[field.Key]
		matches := resolveEntries(raw, state.Materials)
		if len(matches) == 1 {
			result.Values[field.Key] = matches[0]
		} else if len(matches) > 1 {
			return result, "Какой материал: " + labels(matches, state.Materials) + "?", nil
		} else {
			return result, "Материал «" + raw + "» не найден. Уточните код.", nil
		}
	}
	if raw := result.Values["request"]; raw != "" {
		found := false
		for _, request := range state.Requests {
			if strings.EqualFold(request.ID, raw) {
				result.Values["request"] = request.ID
				found = true
				break
			}
		}
		if !found {
			return result, "Заявка «" + raw + "» не найдена. Уточните номер.", nil
		}
	}
	result.Items = slices.Clone(base.Items)
	for _, edit := range parsed.Items {
		if edit.Operation != "add" && edit.Operation != "set" && edit.Operation != "remove" {
			return base, "", fmt.Errorf("unknown item operation")
		}
		if edit.Quantity < 0 || (edit.Operation != "remove" && edit.Quantity == 0 && len(base.Items) == 0) {
			return base, "", fmt.Errorf("invalid item quantity")
		}
		matches := resolveEntries(edit.Material, state.Materials)
		if len(matches) > 1 {
			position := Item{Unresolved: edit.Material, Quantity: edit.Quantity, Suggestions: matches}
			result.Items = putUnresolved(result.Items, position)
			continue
		}
		if len(matches) == 0 {
			position := Item{Unresolved: edit.Material, Quantity: edit.Quantity, Suggestions: similarSKUs(edit.Material, state.Materials)}
			result.Items = putUnresolved(result.Items, position)
			continue
		}
		sku := matches[0]
		found := -1
		for i, item := range result.Items {
			if item.SKU == sku || item.Unresolved != "" && (item.Unresolved == edit.Material || slices.Contains(item.Suggestions, sku)) {
				found = i
				break
			}
		}
		if edit.Operation == "remove" {
			if found >= 0 {
				result.Items = slices.Delete(result.Items, found, found+1)
			}
			continue
		}
		quantity := edit.Quantity
		if found >= 0 {
			old := result.Items[found]
			if quantity == 0 {
				quantity = old.Quantity
			} else if edit.Operation == "add" && old.SKU == sku {
				quantity += old.Quantity
			}
			result.Items[found] = Item{SKU: sku, Quantity: quantity}
		} else {
			result.Items = append(result.Items, Item{SKU: sku, Quantity: quantity})
		}
	}
	for _, item := range result.Items {
		if item.Unresolved != "" {
			if len(item.Suggestions) > 0 {
				return result, "Какой материал «" + item.Unresolved + "»: " + labels(item.Suggestions, state.Materials) + "?", nil
			}
			return result, "Уточните материал «" + item.Unresolved + "»", nil
		}
	}
	var missing []string
	for _, field := range action.Fields {
		if !field.Required {
			continue
		}
		if field.Kind == "items" {
			if len(result.Items) == 0 {
				missing = append(missing, "материалы и количество")
			} else if slices.ContainsFunc(result.Items, func(item Item) bool { return item.Quantity <= 0 }) {
				missing = append(missing, "количество материала")
			}
		} else if field.Kind != "file" && strings.TrimSpace(result.Values[field.Key]) == "" {
			missing = append(missing, strings.ToLower(field.Label))
		}
	}
	if len(missing) > 0 {
		return result, "Уточните " + strings.Join(missing[:min(2, len(missing))], " и ") + "?", nil
	}
	if action.ID == "plan_seasonal_purchase" {
		for _, key := range []string{"months", "safetyPercent"} {
			if _, err := strconv.Atoi(result.Values[key]); err != nil {
				return result, "Уточните числовое значение «" + key + "»", nil
			}
		}
	}
	return result, "", nil
}

func putUnresolved(items []Item, next Item) []Item {
	for i, item := range items {
		if item.Unresolved == next.Unresolved {
			if next.Quantity == 0 {
				next.Quantity = item.Quantity
			}
			items[i] = next
			return items
		}
	}
	return append(items, next)
}

func resolveEntries(raw string, options []Entry) []string {
	query := normalize(raw)
	if query == "" {
		return nil
	}
	for _, entry := range options {
		if normalize(entry.ID) == query || normalize(entry.SKU) == query || normalize(entry.Name) == query {
			return []string{entry.ID + entry.SKU}
		}
	}
	var result []string
	for _, entry := range options {
		name := normalize(entry.Name)
		for _, word := range strings.Fields(query) {
			if len([]rune(word)) < 4 {
				continue
			}
			prefix := string([]rune(word)[:4])
			if strings.Contains(name, prefix) {
				result = append(result, entry.ID+entry.SKU)
				break
			}
		}
	}
	return result
}

func labels(ids []string, options []Entry) string {
	var names []string
	for _, id := range ids {
		for _, entry := range options {
			if entry.ID+entry.SKU == id {
				names = append(names, entry.Name+" ("+id+")")
			}
		}
	}
	return strings.Join(names, ", ")
}

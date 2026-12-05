package forecast

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"hash/fnv"
	"slices"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"
)

const MaxRecords = 48_000
const maxDemand = 1_000_000_000
const MonthLayout = "2006-01"

type Key struct{ WarehouseID, SKU string }

type Record struct {
	WarehouseID string `json:"warehouseId"`
	SKU         string `json:"sku"`
	Month       string `json:"month"`
	Demand      int64  `json:"demand"`
}

type HistoryData struct {
	Source  string   `json:"source"`
	Records []Record `json:"records"`
}

type History struct {
	Source   string
	Revision string
	Count    int
	series   map[Key][]Record
}

func ParseMonth(value string) (time.Time, error) {
	month, err := time.Parse(MonthLayout, value)
	if err != nil || month.Format(MonthLayout) != value || month.Year() < 1900 {
		return time.Time{}, fmt.Errorf("Укажите месяц в формате ГГГГ-ММ")
	}
	return month, nil
}

func firstMonth(now time.Time) time.Time {
	return time.Date(now.Year(), now.Month(), 1, 0, 0, 0, 0, time.UTC)
}

func ValidID(value string) bool {
	return value != "" && len(value) <= 256 && utf8.ValidString(value) && strings.TrimSpace(value) == value &&
		strings.IndexFunc(value, unicode.IsControl) < 0
}

func NewHistory(data HistoryData) (History, []byte, error) {
	switch data.Source {
	case "synthetic", "actual":
	case "none":
		if len(data.Records) != 0 {
			return History{}, nil, fmt.Errorf("Для истории укажите источник synthetic или actual")
		}
	default:
		return History{}, nil, fmt.Errorf("Для истории укажите источник synthetic или actual")
	}
	if len(data.Records) > MaxRecords {
		return History{}, nil, fmt.Errorf("В истории допускается не более %d записей", MaxRecords)
	}
	records := slices.Clone(data.Records)
	if records == nil {
		records = []Record{}
	}
	slices.SortFunc(records, func(a, b Record) int {
		if cmp := strings.Compare(a.WarehouseID, b.WarehouseID); cmp != 0 {
			return cmp
		}
		if cmp := strings.Compare(a.SKU, b.SKU); cmp != 0 {
			return cmp
		}
		return strings.Compare(a.Month, b.Month)
	})
	series := make(map[Key][]Record)
	for _, row := range records {
		if !ValidID(row.WarehouseID) || !ValidID(row.SKU) {
			return History{}, nil, fmt.Errorf("Каждая запись истории должна содержать warehouseId и sku")
		}
		if _, err := ParseMonth(row.Month); err != nil {
			return History{}, nil, fmt.Errorf("Проверьте месяц для материала %q на складе %q", row.SKU, row.WarehouseID)
		}
		if row.Demand < 0 || row.Demand > maxDemand {
			return History{}, nil, fmt.Errorf("Спрос для %q за %s должен быть целым числом от 0 до %d", row.SKU, row.Month, maxDemand)
		}
		key := Key{row.WarehouseID, row.SKU}
		prior := series[key]
		if len(prior) != 0 && prior[len(prior)-1].Month == row.Month {
			return History{}, nil, fmt.Errorf("Повтор записи %q / %q за %s", row.WarehouseID, row.SKU, row.Month)
		}
		series[key] = append(prior, row)
	}
	raw, err := json.Marshal(HistoryData{Source: data.Source, Records: records})
	if err != nil {
		return History{}, nil, err
	}
	sum := sha256.Sum256(raw)
	return History{Source: data.Source, Revision: hex.EncodeToString(sum[:]), Count: len(records), series: series}, raw, nil
}

func (h History) Records(key Key, now time.Time) []Record {
	series := h.series[key]
	before := firstMonth(now).Format(MonthLayout)
	count, _ := slices.BinarySearchFunc(series, before, func(row Record, month string) int {
		return strings.Compare(row.Month, month)
	})
	return append([]Record{}, series[:count]...)
}

func Demo(snapshot Snapshot, now time.Time) (HistoryData, error) {
	const historyMonths = 48
	pairs := snapshot.positions()
	if len(pairs) == 0 {
		return HistoryData{}, fmt.Errorf("Добавьте остатки или заявки, чтобы создать демо-историю")
	}
	if len(pairs)*historyMonths > MaxRecords {
		return HistoryData{}, fmt.Errorf("Слишком много позиций для демо-истории. Загрузите файл истории")
	}
	data := HistoryData{Source: "synthetic", Records: make([]Record, 0, len(pairs)*historyMonths)}
	for key := range pairs {
		seed := fnv.New64a()
		_, _ = seed.Write([]byte("XStack-forecast-v1\x00" + key.WarehouseID + "\x00" + key.SKU))
		value := seed.Sum64()
		for offset := -historyMonths; offset < 0; offset++ {
			month := firstMonth(now).AddDate(0, offset, 0)
			phase := (int(month.Month()) - 1 + int(value%12)) % 12
			demand := int64(8+value%57)*int64(10+2*min(phase, 12-phase))/10 + int64((value^uint64(month.Year()*113+int(month.Month())*29))%13)
			data.Records = append(data.Records, Record{key.WarehouseID, key.SKU, month.Format(MonthLayout), demand})
		}
	}
	return data, nil
}

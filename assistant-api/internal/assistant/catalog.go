package assistant

import (
	"encoding/json"
	"errors"
	"strings"
)

type Field struct {
	Key      string `json:"key"`
	Label    string `json:"label"`
	Kind     string `json:"kind"`
	Required bool   `json:"required"`
}

type Action struct {
	ID       string   `json:"id"`
	Label    string   `json:"label"`
	Fields   []Field  `json:"fields"`
	Write    bool     `json:"write"`
	Examples []string `json:"-"`
}

func field(key, label, kind string) Field { return Field{key, label, kind, true} }

var (
	request       = field("request", "Заявка", "request")
	requestNumber = field("id", "Номер заявки", "text")
	warehouse     = field("warehouse", "Склад", "warehouse")
	material      = field("material", "Материал", "material")
	name          = field("name", "Название", "text")
	quantity      = field("quantity", "Количество", "number")
	priority      = field("priority", "Приоритет", "priority")
	items         = field("items", "Материалы и количество", "items")
	from          = field("from", "Откуда", "warehouse")
	to            = field("to", "Куда", "warehouse")
	cost          = field("cost", "Тариф в копейках за единицу", "number")
	duration      = field("duration", "Время в пути в минутах", "number")
	shipment      = field("shipment", "Перевозка", "shipment")
	plan          = field("plan", "План перевозки", "plan")
	file          = field("file", "Файл JSON", "file")
)

var Catalog = []Action{
	{"list_requests", "Показать заявки", []Field{{"warehouse", "Склад", "warehouse", false}, {"status", "Статус", "status", false}, {"material", "Материал", "material", false}, {"priority", "Приоритет", "priority", false}, {"start", "Создана с", "date", false}, {"end", "Создана по", "date", false}}, false, []string{"покажи заявки", "покажи список заявок", "найди ожидающие заявки", "какие заявки созданы за неделю"}},
	{"get_request", "Открыть заявку", []Field{request}, false, []string{"открой заявку", "покажи заявку", "показать заявку", "покажи карточку заявки", "какой статус заявки"}},
	{"shortages", "Показать дефициты", []Field{{"request", "Заявка", "request", false}}, false, []string{"покажи дефицит", "покажи дефициты", "показать дефицит", "дефицит", "дефициты", "чего не хватает", "какие заявки не обеспечены"}},
	{"create_request", "Создать заявку", []Field{requestNumber, warehouse, priority, items}, true, []string{"создай заявку", "создать заявку", "оформи заявку", "оформить заявку", "заведи заявку"}},
	{"cancel_reservation", "Отменить резерв", []Field{request}, true, []string{"отмени резерв", "сними резерв", "освободи зарезервированные материалы"}},
	{"cancel_request", "Отменить заявку", []Field{request}, true, []string{"отмени заявку", "отмени выезд"}},
	{"complete_request", "Выполнить заявку", []Field{request}, true, []string{"выполни заявку", "заверши заявку", "завершить заявку", "отметь заявку выполненной"}},
	{"list_warehouses", "Показать склады", nil, false, []string{"покажи склады", "список складов"}},
	{"list_stock", "Показать остатки", []Field{{"warehouse", "Склад", "warehouse", false}, {"material", "Материал", "material", false}}, false, []string{"покажи остатки", "остатки", "показать остаток", "покажи свободные остатки", "показать свободные остатки", "где есть материал", "сколько свободных единиц"}},
	{"create_warehouse", "Создать склад", []Field{name}, true, []string{"создай склад", "добавь новый склад"}},
	{"receive_stock", "Пополнить остаток", []Field{warehouse, items}, true, []string{"пополни остаток", "пополни остатки", "пополнить остатки", "оприходуй материалы", "добавь к существующему остатку"}},
	{"add_stock", "Добавить остаток", []Field{warehouse, name, quantity}, true, []string{"добавь остаток", "добавь материал на склад"}},
	{"set_stock", "Изменить остаток", []Field{warehouse, material, quantity}, true, []string{"измени остаток", "установи количество", "скорректируй остаток"}},
	{"delete_stock", "Убрать остаток", []Field{warehouse, material}, true, []string{"убери остаток", "убери материал со склада"}},
	{"list_materials", "Показать реестр материалов", nil, false, []string{"покажи реестр материалов", "список материалов", "какие есть материалы"}},
	{"create_material", "Создать материал в реестре", []Field{name}, true, []string{"создай материал", "создать материал", "создай новый материал", "добавь материал в реестр"}},
	{"rename_material", "Переименовать материал", []Field{material, name}, true, []string{"переименуй материал", "измени название материала"}},
	{"delete_material", "Удалить материал из реестра", []Field{material}, true, []string{"удали материал из реестра", "удали материал"}},
	{"list_routes", "Показать маршруты", nil, false, []string{"покажи маршруты", "список маршрутов", "какие тарифы"}},
	{"add_route", "Добавить маршрут", []Field{from, to, cost, duration}, true, []string{"добавь маршрут", "создай маршрут"}},
	{"edit_route", "Изменить маршрут", []Field{from, to, cost, duration, {"newFrom", "Новый склад отправления", "warehouse", false}, {"newTo", "Новый склад назначения", "warehouse", false}}, true, []string{"измени маршрут", "обнови тариф маршрута"}},
	{"delete_route", "Удалить маршрут", []Field{from, to}, true, []string{"удали маршрут", "убери маршрут"}},
	{"plan_delivery", "Рассчитать перевозку", []Field{request}, false, []string{"рассчитай доставку", "подбери варианты перевозки", "покажи самый дешёвый план"}},
	{"plan_seasonal_purchase", "Рассчитать сезонную закупку", []Field{warehouse, field("from", "Начальный месяц (ГГГГ-ММ)", "month"), field("months", "Горизонт: 1 или 3 месяца", "number"), field("safetyPercent", "Страховой запас, %", "number"), {"leadTimeDays", "Срок поставки, дней", "number", false}}, false, []string{"рассчитай сезонную закупку", "покажи сезонный план закупок", "спланируй закупки на сезон", "сезонное планирование"}},
	{"dispatch_plan", "Отправить перевозку по плану", []Field{plan, request}, true, []string{"отправь перевозку", "отправь по плану", "подтверди отправку"}},
	{"list_shipments", "Показать перевозки", []Field{{"request", "Заявка", "request", false}}, false, []string{"покажи перевозки", "что в пути", "где грузы"}},
	{"receive_shipment", "Принять перевозку", []Field{shipment}, true, []string{"прими перевозку", "прими груз", "прими партию"}},
	{"import_json", "Импортировать JSON", []Field{file}, true, []string{"импортируй json", "загрузи файл", "добавь заявки из файла"}},
	{"export_result", "Выгрузить результат", nil, false, []string{"выгрузи результат", "скачай итоговый json", "выгрузи статусы и остатки"}},
	{"export_requests", "Выгрузить заявки", nil, false, []string{"выгрузи заявки", "скачай список заявок"}},
}

func Find(id string) (Action, bool) {
	for _, a := range Catalog {
		if a.ID == id {
			return a, true
		}
	}
	return Action{}, false
}

type Option struct {
	Value string `json:"value"`
	Label string `json:"label"`
}

type Item struct {
	InitialStock      *int64   `json:"initialStock,omitempty"`
	CreateAtWarehouse bool     `json:"createAtWarehouse,omitempty"`
	SKU               string   `json:"sku"`
	Name              string   `json:"name"`
	Quantity          int64    `json:"quantity"`
	Unresolved        string   `json:"unresolved,omitempty"`
	Suggestions       []string `json:"suggestions,omitempty"`
}

type Draft struct {
	Action    string            `json:"action"`
	Version   string            `json:"version,omitempty"`
	DatasetID string            `json:"datasetId,omitempty"`
	Values    map[string]string `json:"values"`
	Items     []Item            `json:"items,omitempty"`
}

type Result struct {
	Draft    *Draft          `json:"draft,omitempty"`
	Choices  []string        `json:"choices,omitempty"`
	Data     json.RawMessage `json:"data,omitempty"`
	Download string          `json:"download,omitempty"`
	JobID    string          `json:"logisticsJobId,omitempty"`
	Message  string          `json:"message,omitempty"`
}

type Input struct {
	Text       string            `json:"text,omitempty"`
	Action     string            `json:"action,omitempty"`
	Values     map[string]string `json:"values,omitempty"`
	Items      []Item            `json:"items,omitempty"`
	Attachment json.RawMessage   `json:"attachment,omitempty"`
}

func Validate(a Action, d Draft, file json.RawMessage) error {
	for _, f := range a.Fields {
		got := strings.TrimSpace(d.Values[f.Key])
		if !f.Required {
			continue
		}
		switch f.Kind {
		case "file":
			if len(file) == 0 {
				return errors.New("Приложите файл JSON")
			}
		case "items":
			if len(d.Items) == 0 {
				return errors.New("Укажите хотя бы один материал")
			}
			for _, i := range d.Items {
				if i.InitialStock != nil && (i.SKU != "" || i.Name == "" || *i.InitialStock <= 0 || *i.InitialStock > 1_000_000_000) {
					return errors.New("Укажите допустимый начальный остаток нового материала")
				}
				if i.Unresolved != "" && i.SKU == "" && i.Name == "" {
					return errors.New("Уточните материал «" + i.Unresolved + "»")
				}
				if (i.Name == "" && i.SKU == "") || i.Quantity <= 0 {
					return errors.New("Укажите материал и положительное количество в каждой строке")
				}
			}
		default:
			if got == "" {
				return errors.New("Заполните поле «" + f.Label + "»")
			}
		}
	}
	return nil
}

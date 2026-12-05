# Черновой HTTP API v0 — согласовать с backend

Внутренний контракт приложения, НЕ «Правила и формат данных» организаторов. Все поля и URL можно изменить после созвона, если сохранить семантику. Официальный входной файл передаётся неизменённым; официальный выходной файл формируется backend согласно приложению и эталонам. Схема ниже нужна для разработки UI сейчас.

| Метод | URL | Действие | Ответ |
|---|---|---|---|
| GET | /api/health | Проверка запуска | 200 {"ok":true} |
| GET | /api/state | Текущий снимок | 200 StateDto (пустой, если нет набора) |
| POST | /api/import | multipart/form-data, поле file | 200 StateDto после распределения |
| POST | /api/requests/{id}/cancel | Отмена действующего резерва | 200 StateDto после перераспределения |
| GET | /api/export | Выгрузка результата | 200 application/json; Content-Disposition attachment |

Предлагаемые ошибки: 400 невалидный файл, 404 неизвестная заявка, 409 отмена невозможна или устаревшая версия, 413 слишком большой файл (лимит согласовать), 500 внутренняя ошибка. JSON ошибки: `{ "error": { "code": "INVALID_INPUT", "message": "Понятная причина" } }`. Не возвращать стек-трейсы пользователю. Атомарность на сервере; ответ на ошибку не меняет рабочий набор.

Предлагаемый DTO TypeScript (wire names можно поменять через mapper):

```ts
type Items = Record<string, number>;
type RequestStatus = 'reserved' | 'waiting' | 'cancelled';
interface RequestDto {
  id: string;
  priority: 1 | 2 | 3;
  items: Items;
  status: RequestStatus;
  shortages: Items;  // для ожидающих, только положительные количества
}
interface StateDto {
  loaded: boolean;
  revision: number; // увеличивается при успешном изменении; не версия схемы
  stock: Items;     // суммарное количество на исходном складе, если доступно
  free: Items;      // свободные остатки
  requests: RequestDto[];
  features?: { multiWarehouse: boolean; logistics: boolean };
}
```

Пустой снимок: loaded=false, revision=0, stock={}, free={}, requests=[]. Примеры `fixtures/state_after_import.json` и `fixtures/state_after_cancel.json` рассчитаны по официальному demo, но это **внутренние DTO, не эталон экспорта**. `stock` не равно `free`; разность соответствует действующим резервам в односкладском режиме.

UI API-адаптер: `getState(): Promise<StateDto>`, `importFile(file: File): Promise<StateDto>`, `cancelReservation(id: string): Promise<StateDto>`, `exportResult(): Promise<Blob>`. HTTP-клиент кодирует ID в URL, не выставляет multipart Content-Type вручную, проверяет статус ответа и нормализует ошибки. Запросы изменения не ретраятся автоматически. После мутации обновлять все представления снимка; не позволять позднему GET затирать более новую revision. Если backend не вводит revision, исключить пересечение запросов на клиенте/инвалидировать после мутации. Весь код транспортных преобразований сосредоточен в api-слое.

Go-реализация владеет состоянием на уровне серверного сервиса. В HTTP режиме mock не подключается при ошибке сети. Vite dev proxy `/api` на локальный backend, в сборке — same-origin reverse proxy или документированный конфиг CORS; не фиксировать порт, не согласованный командой (предложение 8080).

Вопросы к созвону: точный wire-format snapshot, код ошибки и HTTP статусы, формат загрузки (multipart или raw JSON), сортировка ID, официальный формат export, порт, поддержка расширенного режима, политика concurrent mutations. Не менять UI ради каждого различия API: менять адаптер.

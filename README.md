# Резерв материалов — Hack iN Home 2026

Рабочее место диспетчера: импорт набора, полный резерв по приоритету, просмотр дефицита, отмена резерва и выгрузка JSON. Основной фронтенд запускается с локальным mock API; режим HTTP предназначен для подключения Go-сервера команды. Формат импорта и экспорта пока **временный**: в полученном пакете нет официального приложения «Правила и формат данных» и двух эталонов.

## Быстрый запуск

Требуется Node.js 22+ и npm 10+.
На текущем хосте системных `node`/`npm` нет; проверки выполнены через комплектный runtime Codex. Docker-запуск не требует локального Node.

```bash
cd frontend
npm ci
npm run dev:mock
```

Открыть <http://localhost:5173>. Кнопка «Загрузить демо» берёт копию `testdata/demo.json`; можно импортировать любой файл в описанном ниже временном формате. Данные mock хранятся в памяти вкладки.

HTTP режим, когда готов backend:

```bash
cd frontend
npm run dev:http
```

Vite пересылает `/api` на `http://localhost:8080` (переопределяется `VITE_API_PROXY_TARGET`). В production сборке `VITE_API_MODE=http` по умолчанию, запросы идут на same-origin `/api`; нужен reverse proxy на backend. `VITE_API_BASE_URL` может задать иной базовый URL. При ошибке HTTP приложение показывает ошибку и не переключается на mock.

```bash
cd frontend
npm run typecheck
npm test
npm run build
```

Docker демонстрация mock: `docker build -f frontend/Dockerfile --build-arg VITE_API_MODE=mock -t rtk-frontend .` и `docker run --rm -p 8088:80 rtk-frontend`; открыть <http://localhost:8088>. Для реального режима собрать с `--build-arg VITE_API_MODE=http`, а `/api` направить на backend через reverse proxy.

## Открытый сценарий

Импортировать [demo.json](testdata/demo.json). R103, R101 и R104 получают резерв; R102 ожидает 2 CORD и 2 ONT. Свободно CORD 2, ONT 2, ADAPTER 1. Скачать первый JSON. Отменить R101: R102 получает резерв, R103 и R104 сохраняют свои резервы. Свободно CORD 0, ONT 1, ADAPTER 0. Скачать второй JSON. Импорт неверного файла показывает причину и сохраняет текущий набор.

Временный вход: `{ "stock": {"SKU": 6}, "requests": [{"id":"R1","priority":1,"items":{"SKU":2}}] }`. Статусы и экспорт в mock являются **внутренним предложением**, а не официальными эталонами. Заменять формат в `frontend/src/api/` и `frontend/src/mocks/validation.ts` после получения официальных правил.

## Командная интеграция

- [Черновой HTTP контракт](docs/API.md), [контракт складов и логистики](docs/MULTI_WAREHOUSE.md), [вопросы и чеклист](docs/HANDOFF.md), [фактически выполненные проверки](docs/VERIFICATION.md).
- Владельцы Go: `cmd/server`, `internal/domain`, `internal/backend`, `internal/warehouse`, `logistics`. Эти каталоги пока не созданы на `main`. Mock не является финальным backend.
- Резервный Go backend находится в локальной ветке `rescue/mvp` и соседнем worktree `../rtk-rescue-mvp`; его код не следует автоматически сливать с работой команды.
- `origin` уже настроен. После ревью локальной основы владелец может выполнить `git push -u origin main`; этот шаг не выполняется автоматически.

Для сдачи нужны официальный формат и эталоны, реальный backend с HTTP прогоном, репозиторий, презентация, скринкаст 1–2 минуты и ФИО максимум двух выступающих. Дополнительный многоскладской экран в mock — синтетическая симуляция и не влияет на обязательные баллы.

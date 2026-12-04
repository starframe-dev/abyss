# Архитектура модулей Abyss

## Модель слоёв

Каждый Go-пакет `internal/<layer>/<module>` считается отдельным модулем; путь физически задаёт слой и владельца. Межмодульный контракт — экспортированные идентификаторы корневого Go-пакета. В текущей структуре нет вложенных Go-пакетов внутри модулей; импорт корневого пакета использует его публичный API.

| Уровень | Пакеты | Ответственность |
|---|---|---|
| L0 foundation | Пока пуст | Независимые универсальные примитивы; не добавляем искусственные модули без необходимости |
| L1 platform | `internal/platform/{cellmetrics,fetcher,framebuffer,pixelcolor}` | Геометрия ячеек, HTTP transport, pixel buffer и нейтральный RGB контракт |
| L2 features | `internal/features/{ascii,asciirender,browser,css,dom,js,layout,render,renderer}` | Законченные возможности браузера и HTML/CSS/JS/render pipeline; `renderer` — deprecated legacy |
| L3 application | `internal/application/bootstrap`, корневой `main` | Сборка приложения и запуск TUI/headless CLI |

Устаревший пустой пакет `internal/features/renderer` считается техническим legacy-пакетом без внутренних зависимостей.

## Правило зависимостей

Каждый внутренний импорт обязан идти в тот же слой или ровно на один слой ниже: `layer(source) - layer(target) ∈ {0, 1}`. Внутри одного слоя пакеты являются отдельными модулями; Go import graph не допускает циклов. Зависимости на внешние Go-модули в проектный граф не входят.

`internal/features/browser` — функциональность продукта (L2), а не composition root: он координирует DOM, CSS, JS, layout, fetch и render для браузерной возможности. `internal/application/bootstrap` собирает Bubble Tea программу, а корневой `main` остаётся тонким CLI entrypoint ради совместимости `go run .`. Команды из `cmd/` — developer tools/fixtures, не production application modules; этот валидатор не классифицирует их.

## Проверка

CI запускает `scripts/check-architecture.sh`, который проверяет, что каждый production-пакет `internal/...` классифицирован, а каждый прямой внутренний импорт удовлетворяет правилу слоёв. `go list` предоставляет production import graph; корректность публичного API на уровне экспортированных символов и семантическая обоснованность межмодульных связей требуют обычного code review и не выводятся автоматически из имени пакета.

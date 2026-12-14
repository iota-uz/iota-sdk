# Страница «Настройки времени выполнения» (`/settings/runtime`)

Runtime settings (`pkg/runtimesettings`, #995) — типизированные настройки, которые код регистрирует
через `composition.AddRuntimeSettings` / `ContributeRuntimeSettings`, а тенант переопределяет без
деплоя. Модуль `core` даёт им одну общую страницу в settings hub: Solid-экран
`modules/core/presentation/runtimesettings` поверх HTTP JSON API `/api/settings/runtime`.

## Подключение

Ничего делать не нужно: страница входит в `core` (кроме `SkipAdminControllers`) и несёт свой
собранный бандл (`modules/core/presentation/runtimesettings/dist`, закоммичен, отдаётся на
`/assets/runtime-settings/`). Карточка `core.runtime_settings` в разделе «Общие» hub видна
держателям `RuntimeSettings.Read` или `RuntimeSettings.Update`; убрать или перенести её —
`composition.RemoveSettingsPagesByKey(builder, core.SettingsPageRuntime)` и
`core.RuntimeSettingsSettingsPage()`.

## Права

Сама страница открыта любому вошедшему пользователю: API отдаёт только настройки, чей
`ReadPermission` пользователь проходит, и для каждой — `can_write` по `WritePermission`.
Настройка без `WritePermission` показывается только для чтения всем. Пользователь, которому не
видна ни одна настройка, видит пустое состояние.

## Ссылка на группу

`/settings/runtime?group=<Group.Key>` открывает одну группу. Так приложение заменяет свои
страницы-настройки: карточка в hub со своим `Href` или редирект старого маршрута, без контроллера и
шаблона:

```go
composition.AddSettings(b, settings.GeneralSection(types.SettingsPage{
    Key: "granite.osago24", Name: "Settings.Osago24", Href: "/settings/runtime?group=osago24",
    Permissions: []permission.Permission{corepermissions.RuntimeSettingsRead},
}))
```

Группы переключаются горизонтальными табами («Все группы» и по табу на группу в порядке
`Group.Order`); активный таб — это `?group=`. Счётчик таба — число настроек группы, которые проходят
поиск и фильтр «Только изменённые», так что видно, где совпадения. На узком экране ряд табов
прокручивается вбок и держит активный таб в поле зрения; стрелки, Home и End переключают табы.
Поиск (`?q=`) и фильтр «Только изменённые» (`?overridden=1`) тоже живут в URL и работают вместе с
табом; неизвестная группа показывает все настройки с предупреждением.

## Что умеет экран

- Группы в порядке `Group.Order`; в строке — переведённые название и описание, ключ, значение с
  `Unit`, источник («По умолчанию» / «Изменено», кто и когда изменил, значение по умолчанию).
- Редактор по типу: `bool` — переключатель (сохраняется сразу), `int64` / `float64` — поле с
  единицей (целое уходит точными цифрами, десятичная запятая принимается), `duration` — поле с
  подсказкой формата Go (`500ms`, `30s`, `5m`, `1h30m`), `string` — поле, `enum` — список с
  переведёнными вариантами. Enter сохраняет, Esc отменяет.
- Ошибки: формат проверяется в браузере; отказ сервера (в том числе хук `Validate` настройки)
  показывается под полем его текстом. Конфликт ревизий перечитывает настройку и сообщает об этом.
- `RequireReason`: сохранение и сброс открывают диалог, где причина обязательна; без неё запрос не
  уходит. В списке такие настройки отдельным бейджем не помечаются. Сброс любой настройки подтверждается диалогом (причина необязательна).
- «История»: панель с аудитом `runtime_settings_history` — действие, старое → новое значение, причина,
  автор и время, постранично.

## Проверки

```sh
go test ./modules/core/presentation/runtimesettings/ ./modules/core/ -run 'RuntimeSettings|Settings|Bundle'
go run ./cmd/iota-solid -module modules/core/presentation/runtimesettings -catalog web/solid-features.generated.ts -check
cd modules/core/presentation/runtimesettings/web
pnpm typecheck && pnpm test           # модель, клиент API, экран (jsdom)
pnpm build:bundle                     # пересобрать dist после изменения экрана; pnpm check:bundle — проверка
pnpm test:browser                     # Playwright на fixture: сценарии, axe и VR (1366/1440/390, светлая/тёмная)
pnpm test:browser --update-snapshots  # обновить Linux-baseline
```

E2E против настоящего сервера — `e2e/tests/core/runtime-settings.spec.ts`: dev-сервер (`-tags dev`)
регистрирует showcase-настройки всех типов из `internal/devshowcase`.

Fixture открывается так: `node ./fixtures/runtime-settings/build-css.mjs && pnpm vite fixtures/runtime-settings`
с параметрами `?scenario=empty|error|loading`, `?readOnly`, `?conflictOnce`, `?historyFails`,
`?delay=<мс>`, `?lang=ru|uz|uz-Cyrl`, `?theme=dark`, `?group=`, `?q=`, `?overridden=1`.

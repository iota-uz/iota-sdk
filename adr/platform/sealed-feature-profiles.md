---
id: sealed-feature-profiles
title: Профиль сборки ограничивает поверхности модулей IOTA SDK
status: accepted
date: 2026-12-16
deciders: [diyorkhaydarov]
area: platform
applies_to:
  - pkg/composition/**
  - pkg/entitlements/**
  - pkg/bootstrap/**
  - cmd/iota-profile/**
  - cmd/iota-license/**
  - cmd/iota-solid/**
  - internal/solidgen/**
tags: [composition, licensing, solidjs, on-premise]
refs: []
supersedes: []
superseded_by: []
---

## Решение

Вендор хранит версионированный JSON-профиль в репозитории продукта. Один и
тот же файл определяет доступные поверхности Go и каталог Solid для Vite.
Профиль содержит имя и каталог ключей с булевыми значениями. Перечислите все
ключи, на которые ссылается код Go или которые объявлены в `solid.WithFeature`.
Для отключённых фич укажите `false`, например `"claims": false` в профиле без
претензий. Политика запрещает отсутствующие ключи. `iota-profile` выпускает
константы для объявленных ключей, а `iota-solid` отклоняет экран с необъявленным
ключом.

Пример для образа Granite с претензиями и внутренним ЭДО.

```json
{
  "name": "claims-and-edo",
  "features": { "claims": true, "edo": true, "reporting": false }
}
```

Сборка генерирует пакет Go в чистом рабочем каталоге. Он экспортирует
`FeatureClaims`, `IncludeClaims` и `Profile()`. Точка входа передаёт
`bootstrap.WithBuildProfile(releaseprofile.Profile())` в `NewRuntime`.
При прямой работе с Engine передайте `composition.WithEntitlementPolicy`
в `NewBuildContext`.

```sh
(
  set -e
  mkdir -p internal/releaseprofile
  profile_tmp=$(mktemp internal/releaseprofile/.profile.XXXXXX)
  trap 'rm -f "$profile_tmp"' EXIT

  go run github.com/iota-uz/iota-sdk/cmd/iota-profile \
    -profile release/starter.json > "$profile_tmp"
  mv -f "$profile_tmp" internal/releaseprofile/profile.generated.go
  go run github.com/iota-uz/iota-sdk/cmd/iota-solid \
    -module . -catalog web/src/solid-features.generated.ts -profile release/starter.json
  pnpm --dir web exec vite build
)
```

Полный профиль для IOTA ERP указывает `true` для всех продаваемых функций.
Для ограниченных образов IOTA ERP используется тот же процесс с каталогом
ERP. Существующие сборки, которые ещё не объявляют профиль, продолжают
работать с прежними правилами регистрации.

## Границы регистрации и отсечения

Разделите продуктовый модуль на сервисный DI и точки входа. Методы
`CoreProviders(*composition.Builder) error` регистрируют общие репозитории
и сервисы через `Provide*` и `RemoveProvider`. Они остаются доступными
через `Descriptor.Requires`, даже когда поверхность модуля запрещена.
`Descriptor.Feature` ограничивает `Build` и `LocaleFS` целиком.
`Descriptor.RequiresSurfaces` указывает имена компонентов, чьи поверхности
нужны, например для замены контроллера или для дочернего узла навигации.
Compile отклоняет активный компонент, которому нужна запрещённая поверхность.
Для такой зависимости оформляйте поверхность отдельным именованным компонентом.

Для нескольких поверхностей одного модуля поместите регистрацию каждой в
`ForFeature`. Сюда входят контроллеры и RPC, nav, settings, Spotlight,
GraphQL, ресурсы, обработчики событий и hooks с периодическими заданиями.
Гейты окружения применяются внутри этой границы.

```go
func (claimsComponent) Build(b *composition.Builder) error {
    if releaseprofile.IncludeClaims {
        return composition.ForFeature(b, releaseprofile.FeatureClaims, registerClaimsSurface)
    }
    return nil
}
```

Константа должна проверяться **до** построения поверхности или передачи
ссылки на неё. Держите `solid.Import`, регистрацию инициализаторов и ссылки
на шаблоны внутри достижимой только из этой ветки функции. Для отдельного
пакета с `init`, статической инициализацией или `go:embed` исключайте
**сам импорт** файлом с взаимоисключающим build tag или генерируйте для
профиля только список разрешённых импортов. Импорт в общей точке входа
может удерживать инициализацию пакета даже при константе `false`.
Убедитесь, что другие компоненты не монтируют ту же поверхность.

У каждого модульного экрана передайте прямой аргумент
`solid.WithFeature(releaseprofile.FeatureClaims)` в `solid.Import`.
Компилятор сохраняет типизированные bindings для всех экранов. В каталог
Vite попадают import-выражения только для разрешённых поверхностей и общих
экранов без ключа. Для статического обнаружения оставляйте декларацию
`solid.Import` видимой Go-анализатору, например в функции за константной
проверкой. Vite должен брать экраны из сгенерированного каталога. Для экранов
из внешнего SDK-пакета, который поставляется с собственным готовым bundle,
исключите его импорт при сборке Go либо собирайте этот bundle отдельно
с соответствующим профилем. Собирайте в чистый `dist/`, затем встраивайте
только артефакты текущего профиля. Проверка генерации и сборка образа
используют один и тот же JSON.

## Лицензия для одного tenant

```sh
go run github.com/iota-uz/iota-sdk/cmd/iota-license keygen -private vendor.key -public vendor.pub
go run github.com/iota-uz/iota-sdk/cmd/iota-license sign -private vendor.key -manifest manifest.json -out license.json
```

Манифест содержит `customer`, `tenant` (канонический UUID), `edition`,
`features`, `issued_at`, опциональный `expires_at` и `key_id`. Время задаётся
в RFC3339. Вендор хранит закрытый ключ у себя. В варианте образа с обязательной
лицензией вендор вшивает строку из `vendor.pub` и ожидаемый `key_id` в Go-код,
декодирует ключ через `base64.StdEncoding.DecodeString` и передаёт подписанный
файл, ключ и UUID развёртывания в `bootstrap.WithSignedLicense`. Ошибка чтения
файла завершает запуск. Отсутствующий, просроченный, подменённый или выписанный
другому tenant манифест останавливает bootstrap до открытия ресурсов.
Валидность проверяется при запуске и при Compile. Для обновления лицензии
перезапустите процесс.

Пример опции для лицензируемой редакции. `vendor.pub` входит в исходники
сборки, а `license.json` монтируется при развёртывании.

```go
//go:embed vendor.pub
var vendorPublicKey string

const vendorKeyID = "vendor-2026"

func licenseOption(path string, deploymentTenant uuid.UUID) (bootstrap.Option, error) {
    key, err := base64.StdEncoding.Strict().DecodeString(strings.TrimSpace(vendorPublicKey))
    if err != nil {
        return nil, err
    }
    signed, err := os.ReadFile(path)
    if err != nil {
        return nil, err
    }
    return bootstrap.WithSignedLicense(signed, vendorKeyID, ed25519.PublicKey(key), deploymentTenant), nil
}
```

Файл с ключом встраивается через `import _ "embed"`. Передавайте полученную
опцию при каждом запуске лицензируемой редакции.

Лицензия применяется к одному tenant на экземпляр приложения. Granite или
IOTA ERP передаёт ожидаемый UUID из доверенной конфигурации развёртывания и
использует этот же tenant в HTTP, фоновых заданиях и доступе к данным. UUID
нельзя брать из проверяемого файла. Для нескольких независимых лицензий
разворачиваются отдельные экземпляры. Разрешённая серверная поверхность
определяется пересечением профиля и лицензии. Код фич, выключенных только
лицензией, остаётся в артефактах профиля, а лицензия никогда не расширяет его.

`/system/info` показывает профиль и read-only состояния
`disabled_by_build` и `disabled_by_license`. Settings и env могут
дополнительно ограничить доступность уже разрешённой поверхности.

## Проверка

`scripts/check-feature-profile.sh` собирает два профиля из общего JSON,
проверяет Go-символы, содержимое Vite `dist/` и разрешение DI. Положительный
контроль показывает, что оба артефакта действительно включают поверхность
при её добавлении в профиль.

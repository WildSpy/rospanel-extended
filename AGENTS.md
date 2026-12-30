# RosPanel Agent Guide & Workspace Invariants

Проект: **WildSpy/rospanel-extended** — форк [Shu1t3/rospanel-shu1t3](https://github.com/Shu1t3/rospanel-shu1t3), который сам является форком панели управления прокси-серверами [AppsGanin/rospanel](https://github.com/AppsGanin/rospanel). Собственные релизы этого репозитория начинаются с 5.12.2.  
Путь Go-модуля намеренно оставлен `github.com/Shu1t3/rospanel-shu1t3` (`go.mod`, импорты, `go_package` в `internal/xray/statsrpc/stats.proto`): это только имя, код собирается из этого репозитория. Не переименовывать без отдельного решения — переименование затрагивает ~740 файлов и ломает слияния с обоими upstream.  
Архитектура: Распределённая система Master-Node.  
Бэкенд: Go 1.27 + CGO-free SQLite (WAL) + интеграция с Xray-core / Sing-box / WireGuard / AmneziaWG.  
Фронтенд: React 19 SPA + Tailwind CSS v4 + Biome + Playwright (`web/`). Встраивается в Go-бинарник через `web/embed.go`.

---

## 1. Release Workflow (Обязательное правило)

Before pushing changes to a branch that triggers a RosPanel release, merging a release PR, or publishing a release by hand, apply the [rospanel-release-lab skill](.agents/skills/rospanel-release-lab/SKILL.md). Complete its Linux checks for the candidate before the first action that can trigger publication. Reuse the evidence for a release PR that only updates version metadata, after checking its diff and base commit. Report any missing coverage and stop publication until the checks pass or the user explicitly accepts the identified gap.

Особенности релизов этого репозитория:
- Версию поднимает только release-please по Conventional Commits в `main` (`feat` → minor, `fix` → patch); `internal/version/version.go`, `docs/openapi.json` и `.release-please-manifest.json` вручную не правятся. Merge release PR публикует GitHub Release, бинарники `rospanel-linux-{amd64,arm64}` с `SHA256SUMS` и образ `ghcr.io/wildspy/rospanel-extended`.
- После push в `main` release-please сам создаёт и обновляет release PR — перед локальной сборкой или новой работой подтягивать `origin/main`, иначе бинарник получит устаревший номер версии.
- Перед публикацией dev и стабильной версии обязателен `BASELINE_IMAGE=ghcr.io/wildspy/rospanel-extended:<предыдущая стабильная версия> bash scripts/release-preflight.sh`. Укажи фактическую версию вместо заполнителя. Запускай на чистом кандидате, сохрани лог и SHA.
- Общий сценарий собирает SPA, запускает Go-тесты, затем **обязательный** `scripts/integration-lab.sh` (FireHOL, AmneziaWG через Mihomo, прямой и обратный Multi-Hop, NaiveProxy с VLESS и без него, блокировка BitTorrent против настоящих клиентов) и `scripts/release-lab.sh` для Linux arm64 и amd64. Пропущенный интеграционный тест не считается успешным. Нужны Docker с поддержкой обеих архитектур и TUN. Остальные проверки навыка сохраняются.
- Самообновление ставит только строго более новую версию: локальная сборка с тем же номером, что и опубликованный релиз, не перезаписывается до следующего релиза.

---

## 2. Ключевые инварианты проекта

1. **Защита форка (Fork Safeguards)**:
   - Неприкосновенны уникальные подсистемы форка:
     * **Мульти-хоп маршрутизация**: сквозные VLESS цепочки (вход → транзит → выход), редактор `web/src/MultiHopDialog.tsx`, выделенный диапазон портов `28443–28506`, обратные маршруты (`manager_multihop_reverse.go`, `reverse_guard.go`), возвращение на входную ноду.
     * **Лимиты устройств**: отслеживание сессий (`ActiveDeviceCountForUser`), ротация токенов подписки, принудительное завершение соединений.
     * **REALITY & Decoy**: расширенный пул сайтов-доноров РФ и twin names, совмещение decoy и REALITY на порту 443 по SNI, исключение HTTP/3 рекламирования.
     * **Безопасность и хранилище**: brute-guard на уровне `nftables`, идемпотентная обработка дубликатов колонок в миграциях SQLite, сравнение токенов в константном времени.
     * **Инфраструктура**: переменная окружения `ROSPANEL_REPO` для независимого репозитория обновлений.
     * **Telegram WEB-прокси** и прочие возможности форка WildSpy — см. раздел 3.
   - Подробнее: [.agents/rules/fork-safeguards.md](.agents/rules/fork-safeguards.md). При слияниях с upstream руководствоваться навыком [rospanel-sync-upstream](.agents/skills/rospanel-sync-upstream/SKILL.md). Upstream два: AppsGanin/rospanel (основной код) и Shu1t3/rospanel-shu1t3 (защищённые подсистемы выше); при слиянии из любого сохраняются изменения из раздела 3.

2. **Связка фронтенда и бэкенда**:
   - Фронтенд компилируется в `web/dist` и встраивается в Go-бинарник через `web/embed.go` (`//go:embed all:dist`).
   - При любых изменениях в директории `web/` обязательно выполнить:
     * `npm --prefix web run typecheck`
     * `npm --prefix web run lint`
     * `npm --prefix web run build` (обязательно до компиляции Go или прогона Go-тестов, зависящих от встроенного фронтенда).

3. **Синхронизация мультиязычности (i18n)**:
   - Поддерживаются строго 5 языков: Русский (`ru`), Английский (`en`), Фарси (`fa`), Арабский (`ar`), Китайский (`zh`).
   - Любое изменение текста UI требует обновления **всех 5 файлов** в `web/src/i18n/`.
   - Добавление ошибок/сообщений бэкенда требует обновления **всех 5 файлов** в `internal/i18n/` и запуска кодогенерации `go generate ./internal/i18n/...`.
   - Тесты `callsites_test.go` и `TestCatalogsMatch` проверяют синхронность в CI. Подробнее: [.agents/rules/i18n-synchronization.md](.agents/rules/i18n-synchronization.md).

4. **База данных и SQLite миграции**:
   - База работает в режиме WAL на `modernc.org/sqlite` (single-writer).
   - Запрещено удерживать транзакции во время сетевых запросов или долгих операций ввода-вывода (во избежание lock starvation).
   - Миграции `ALTER TABLE` должны быть строго идемпотентными. Номера миграций назначаются с запасом, чтобы не конфликтовать с апстримом. Подробнее: [.agents/rules/sqlite-and-migrations.md](.agents/rules/sqlite-and-migrations.md).

5. **Генерация конфигураций Xray**:
   - Конфигурации Xray генерируются детерминированно в `internal/xray/`.
   - Выключенные протоколы и фичи (например, REALITY) не должны порождать фантомные или невалидные секции в `config.json`.
   - Для проверки интеграции с Xray используется `RP_XRAY_BIN`. Подробнее: [.agents/rules/xray-and-networking.md](.agents/rules/xray-and-networking.md).

---

## 3. Возможности форка WildSpy/rospanel-extended

Добавлены поверх Shu1t3/rospanel-shu1t3 5.12.1 и защищены так же, как подсистемы из раздела 2.

1. **Telegram WEB-прокси** (`feat(mtproto)`, Telegram Desktop 7.1+, Android, iOS) — рядом с fake-TLS полосой MTProto, без внешних бинарников:
   - Код: `internal/mtproto/web.go` (релей), `webpage.go` (страница-мост), `webcap.go` (капабилити и ссылки), `webframe.go` (кодек кадров), `ws.go` (WebSocket RFC 6455); тесты `web_test.go`, `internal/core/manager_mtproto_web_test.go`.
   - Протокол — Telegram «WEB proxy protocol v1»: tdesktop `docs/web-proxy-plan.md`, telegramdesktop/tproxy-server `PROTOCOL.md`, `ANDROID.md`, `IOS.md`. Капабилити `base64url(HMAC-SHA256(0xdd‖secret, "tdesktop-web-proxy-bridge-v1\n"+host))`; ссылка `tg://webproxy?server=<host>&secret=dd<hex>`, порт 443 неявный. Транспорт страницы (carrier) — WebSocket `/api/v1/ws` с субпротоколом `tproxy-v1.<token>`.
   - Инварианты: мост обслуживается собственным сайтом сервера на :443 перед decoy (`MTProtoWebHandler` в `cmd/rospanel/service.go`, `WebHandler` в `internal/nodeagent/agent.go`); любой запрос без верной капабилити или токена уходит на decoy; капабилити сверяется в константном времени, токены одноразовые и живут 2 минуты; каждый поток идёт через тот же `serve()` и `mtproto-in` Xray под UUID пользователя (статистика, лимиты устройств, скорость, маршрутизация); память ограничена окнами 4 MiB на поток и лимитами carrier; секрет никогда не попадает в страницу.
   - Условия: свой домен сервера (`Settings.OwnName`) и TCP-TLS на 443 (`MTProtoWebCandidate`); у ноды — доверенный сертификат и агент, сообщающий `SyncRequest.MTProtoWeb`. Режим «Только WEB» (`MTProtoWebOnly`) не открывает порт fake TLS.
   - Хранилище и протокол нод: миграция `0160_mtproto_web.sql` (`settings.mtproto_web`, `settings.mtproto_web_only`, `nodes.serves_mtproto_web`); у нод переключатели в `NodeConnections`; `nodeapi.MTProtoState.Web`. UI — карточка MTProto в `web/src/ConnectionsEditor.tsx`; ссылки — `internal/link/mtproto.go`, карточка «· WEB» и QR `/tg/<id>-web.png` на странице подписки.
2. **Источник релизов и самообновления** (`fix(update)`): `internal/updater.Repo = "WildSpy/rospanel-extended"`, `REPO`/`IMAGE` в `install.sh`, команда установки кандидата при переезде мастера через `updateRepo()`; `ROSPANEL_REPO` по-прежнему переопределяет. Ссылки установки в README и `scripts/generate-release-notes.sh` указывают на этот репозиторий.
3. **Переход с AppsGanin/rospanel** (`fix(store)`): `upstreamRenames` в `internal/store/store.go` переносит записи `schema_migrations` upstream (0066..0085) под имена форка (0070..0092) в одной транзакции, чтобы миграции не применялись повторно; тест `internal/store/upstream_migrations_test.go`. Руководство — README, раздел «Переход с AppsGanin/rospanel».
4. **`install.sh --update-node`** (`feat(nodes)`): переводит установленную ноду на агент этого репозитория (проверка SHA256SUMS, `rospanel.prev` для отката, `/var/lib/rospanel-node` не трогается); `GET /api/update` отдаёт `repo`, вкладка «Серверы» показывает команду для нод «новее панели».
5. **Токен `--color-onbrand` в `@theme`** (`web/src/index.css`): без объявления Tailwind v4 не генерирует `bg-onbrand`/`text-onbrand` (бегунок включённого `Switch` сливался с дорожкой). Новые цвета, которые задаёт `brand.tsx` во время работы и используют классы Tailwind, тоже объявлять в `@theme`.
6. **Snell v5/v6** (`feat(snell)`): встроенный сервер на `github.com/sagernet/sing-snell` (v6 — из модуля; v5 — копия `internal/snell/upstream` с патчем общего кэша соли, иначе ~6 МБ на пользователя; при обновлении библиотеки перенести патч, см. `upstream/README.md`, путь исключён из golangci).
   - Модель: порт на пользователя `SnellPortBase + users.snell_slot - 1` (`model.SnellPortFor`), ключ — UUID. Слоты выдаются лениво (`Manager.claimSnell` → `Store.ClaimSnellSlots`), наименьший свободный, держатся до удаления пользователя. `unsafe-raw` не предлагается (нет ключа — нет пользователя); QUIC proxy mode v5 библиотекой не поддерживается.
   - Каждый поток идёт в Xray через `snell-in` (`vlessin`) под UUID пользователя — статистика, лимиты, маршрутизация. Код: `internal/snell` (сервер, e2e с настоящим Xray: `RP_SNELL_E2E_DIR`), `internal/core/manager_snell.go`, `internal/nodeagent/snell.go`, `internal/link/snell.go` (формат экспорта Shadowrocket), `sub.SnellLinkFor`; в Clash-профиле — `clashSnell`/`clashSnellLine` (`internal/sub/clash_mieru.go`): v5 только ядру mihomo 1.19.26+, v6 — 1.19.34+, Prizrak-Core по тем же порогам. Пороги — нижние границы без верхней (новые версии ядра протокол не теряют); таблица для предпросмотра правил — `clashCoreGates` (`internal/sub/clash_core.go`), сверяется с проверками тестом `TestClashCoreGatesMatchChecks`. Без проверки версии нельзя: mihomo отвергает весь профиль из-за одной непонятной записи.
   - Ноды: `nodeapi.NodeMeta.Snell` (`SnellState` со слотами по email), в дельта-синхронизации слоты едут в `UserRow.SnellSlot` и собираются в `nodestate.Assemble`; `SyncRequest.Snell/SnellError`. Миграция `0161_snell.sql`.
7. **Маскировка трафика mieru** (`feat(mieru)`): traffic pattern mieru (низкая энтропия 32/40/48/56, nonce, фрагментация TCP) в карточке mieru `ConnectionsEditor.tsx`, против ТСПУ, режущего «полностью зашифрованный» трафик.
   - Хранится в кодировке mieru (base64 `TrafficPattern`, как `mieru export traffic-pattern`): `settings.mieru_pattern` (миграция `0163_mieru_pattern.sql`), у нод — `NodeConnections.MieruPattern`; `""` — умолчания mieru, ссылки не меняются. Кодек — `internal/mieru/pattern.go` (`EncodePattern`/`DecodePattern`), API — `model.MieruPattern` (`mieru_pattern`, nil в обновлении сохраняет текущий).
   - Паттерн клиента и сервера независимы: сервер применяет его в `mieru.Listen.Pattern` (смена перезапускает слушатель; у нод — `nodeapi.MieruState.Pattern`, старый агент работает с умолчаниями), клиенты получают его в `traffic-pattern` ссылки `mierus://` и Clash-прокси. Старые ядра ключ игнорируют (mihomo < 1.19.21), low entropy читают mieru 3.35+ (mihomo 1.19.30+). E2E: `TestAgainstRealXray` с `RP_MIHOMO_BIN`.

8. **Правила из 3X-UI и дополнительные гео-базы** (`feat(routing)`): `ext:<файл>.dat:<категория>` рядом с базами Loyalsoldier, а не вместо них. Базы runetfreedom (`geosite_RU.dat` ~97 МБ, `geoip_RU.dat`) известны панели (`internal/geo/extra.go`), свои источники оператор добавляет на вкладке Geo (`settings.geo_sources`, миграция `0178_geo_sources.sql`, `GeoSources.tsx`). Включателей нет: файл скачивается только на сервер, чьи правила его читают; источник, занятый в правилах, не удаляется.
   - Все загрузки `.dat` идут через `geo.Set` (`internal/geo/set.go`): файл ставится, только если он разобран как гео-база, совпал с опубликованным хешем (если есть) и Xray запускается с ним на текущем конфиге (`Supervisor.CheckGeo`); иначе остаётся рабочий. Сбой одного файла не мешает остальным. Адреса оператора — только через `netguard`. Состояние — `geo-state.json` рядом с файлами.
   - Xray читает базы только при запуске: после замены мастер вызывает `Supervisor.GeoChanged` (иначе `Apply` сочтёт конфиг прежним), нода перезапускает Xray, если его конфиг читает изменённый файл (`ReadsGeo`).
   - Пока файла нет, `dropMissingGeo` (`internal/xray/geofiles.go`, `Options.HaveGeo`) не выдаёт читающие его правила: из-за одного такого правила Xray отвергает весь конфиг. Правило без оставшихся адресов удаляется целиком, иначе оно совпало бы со всем трафиком. Так же и с основными `geosite.dat`/`geoip.dat`: запуск их не ждёт, они докачиваются в фоне (`FetchDefaultGeo`, у ноды `fetchDefaultGeo`), после чего конфиг применяется снова. Нода убирает такие правила сама (`DropMissingGeoRaw`). Ноде нужные файлы называют `NodeMeta.GeoExtra` и `GeoSources`; правила уходят ей, когда `SyncRequest.GeoFiles` сообщит о файле, поэтому старый агент работает без них. Если источники ноде недоступны, она берёт копию мастера (`POST …/v1/geo`, токен ноды).
   - «Проверить домен» (`POST /api/routing/probe`, `internal/xray/route_probe.go`): временный Xray с одними правилами сервера отвечает через `RoutingService.TestRoute`; своего разбора правил нет намеренно.
   - Перед сохранением записи проверяются (`manager_routing_check.go`): не совпадающие ни с чем (кавычки, `\\`) и отвергнутые Xray не сохраняются. Вставку списка разбирает `web/src/ruleList.ts`.

9. **Блокировка BitTorrent по содержимому** (`feat(routing)`): `internal/btguard` в дополнение к правилу Xray `protocol: bittorrent` и доменам `model.BittorrentDomains` (трекеры, DHT, Zona). Список трекеров — своя копия (`bittorrent_trackers.txt`), а не `geosite:`: правила, которые панель добавляет сама, не должны зависеть от скачанной базы, иначе без неё Xray отвергает весь конфиг и сервер не обслуживает никого. Порт не признак торрента: другие протоколы на тех же портах опция не затрагивает.
   - Таблица `rospanel_bittorrent` — подписи открытого протокола (рукопожатие, uTP, DHT, UDP-трекер) для клиентов AmneziaWG (`forward`) и для того, что отправляет Xray (`output`).
   - Шифрованные пиры (`peers.go`, таблица `rospanel_btpeers`): первый пакет, похожий на ключ MSE, приходит через NFLOG (нужен только `CAP_NET_ADMIN`, как в юните systemd), сервер сам спрашивает этот адрес. Пир молчит до 96-го байта ключа и сразу отвечает своим; только доказанный адрес с портом блокируется, на час. По одному виду трафика не блокировать: Shadowsocks и MTProto выглядят так же. Частные адреса не опрашиваются.
   - Стенд — `scripts/torrent-lab/` (libtorrent, Transmission, aria2 через Xray и `awg0`), запускается из `scripts/integration-lab.sh`.

10. **Свой сайт-заглушка** (`feat(decoy)`): вкладка «Заглушка» у мастера и нод (`web/src/DecoyEditor.tsx`) — шаблон, ZIP, каталог на диске или обратный прокси.
   - `model.DecoySite` хранится отдельно от `decoy_template` (миграция `0180_decoy_site.sql`); шаблон остаётся запасным для ZIP и каталога, упавший прокси отвечает пустым 502, как Caddy. Обработчики — `internal/decoy` (`site.go`, `archive.go`, `dir.go`, `proxy.go`), сборка — `decoy.Build`.
   - ZIP лежит в `<data>/decoy-sites/<sha256>.zip` и раздаётся из памяти; неиспользуемые (с учётом снимков конфигурации) удаляются через сутки. Нода берёт у мастера только назначенный ей архив (`POST …/v1/decoy`), о состоянии сообщает в `SyncRequest.Decoy`; старый агент отдаёт шаблон.
   - Инварианты: каталог читается через `os.Root`, каталог данных панели, скрытые и серверные файлы (`.php` и т. п.) не отдаются; прокси отказывает адресам самой панели и link-local, распознаёт петлю по `Via`, не рекламирует HTTP/3 и отвечает `Server: Caddy`; запросы, отклонённые на скрытых адресах панели, уходят на сайт без `Authorization` и тела (`decoy.Covert`).

---

## 4. Навигация по правилам и навыкам

- **Точечные правки без лишнего шума**: [.agents/rules/surgical-editing.md](.agents/rules/surgical-editing.md)
- **Дисциплина терминала и проверочные команды**: [.agents/rules/terminal-discipline.md](.agents/rules/terminal-discipline.md)
- **Коммиты и Release-please**: [.agents/rules/changelog-and-commits.md](.agents/rules/changelog-and-commits.md)
- **Идиоматичный Go в контексте RosPanel**: [.agents/rules/go-idiomatic.md](.agents/rules/go-idiomatic.md)
- **Горутины, контексты и блокировки**: [.agents/rules/go-concurrency.md](.agents/rules/go-concurrency.md)
- **Оптимизация токенов и чтение контекста**: [.agents/rules/token-optimization.md](.agents/rules/token-optimization.md)
- **Синхронизация с upstream**: навык [rospanel-sync-upstream](.agents/skills/rospanel-sync-upstream/SKILL.md)
- **Ревью кода перед коммитом**: навык [rospanel-code-review](.agents/skills/rospanel-code-review/SKILL.md)
- **Разработка UI**: навык [rospanel-frontend](.agents/skills/rospanel-frontend/SKILL.md)
- **Отладка Xray**: навык [rospanel-xray-lab](.agents/skills/rospanel-xray-lab/SKILL.md)
- **Оркестрация субагентов**: навык [rospanel-subagents](.agents/skills/rospanel-subagents/SKILL.md)

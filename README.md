# DockCheck

DockCheck проверяет, как контейнер с открытым TCP-соединением завершается при получении SIGTERM. Утилита на Go запускает тестовый сервис на C++17, сопоставляет журнал приложения с состоянием контейнера и временем остановки, затем сохраняет JSON-отчёт.

## Как проходит проверка

```mermaid
sequenceDiagram
    participant G as DockCheck (Go)
    participant E as Docker / Podman
    participant S as TCP-сервис (C++17)
    G->>E: Запустить контейнер и узнать порт
    E->>S: Запустить сервис
    G->>S: Открыть TCP-соединение и отправить PING
    alt graceful или delayed
        S-->>G: PONG
        Note over G,S: Клиент оставляет соединение открытым
    else unready
        Note over G,S: Соединение принято, ответ не пришёл до таймаута
    end
    G->>E: stop с таймаутом 3 с
    E->>S: SIGTERM
    alt delayed
        E->>S: SIGKILL по истечении таймаута
    else graceful или unready
        S-->>E: Штатное завершение
    end
    E-->>G: Команда stop завершена
    G->>E: inspect и logs
    E-->>G: Состояние контейнера и журнал сервиса
    G->>E: Удалить тестовый контейнер
    G->>G: Сопоставить наблюдения со сценарием и записать JSON
```

Схема показывает ожидаемое поведение каждого сценария. В `delayed` код выхода 137 сам по себе не доказывает, что сработал таймаут. DockCheck также проверяет длительность команды `stop`, признак `OOMKilled` и записи сервиса о получении сигнала и завершении работы.

## Быстрый старт с Docker

На Linux с Go 1.20+ и локальным Docker выполните из корня репозитория

```bash
go build -o dockcheck .
docker build -t localhost/dockcheck:dev service
./dockcheck check --engine docker --case graceful
```

Для проверки принудительной остановки выберите `--case delayed`. Для проверки сервиса, который принимает соединение и молчит, выберите `--case unready`. В этом режиме нужен хотя бы один таймаут чтения после отправки PING. Отказ подключения сам по себе даёт FAIL.

## Устройство

- [main.go](main.go) управляет TCP-проверкой, сроками ожидания и вердиктом.
- [engine.go](engine.go) вызывает локальный CLI Docker или Podman и разбирает inspect.
- [server.cpp](service/server.cpp) использует poll и signalfd в одном потоке. Сервис обрабатывает одного клиента за раз.
- [compare.py](compare.py) сводит результаты по сценариям. Для просмотра сохранённых примеров достаточно Python 3.9+.

## Измерения 13 декабря 2026

Эти отчёты сохранены до добавления поля ReadTimedOut. Повторный запуск с новой проверкой прошёл во всех трёх сценариях Docker.

Windows amd64, Docker Desktop с Docker Engine 29.7.2 rootful, Linux 6.18.58.1-microsoft-standard-WSL2, сервис на Debian 12. [Исходные отчёты](examples/) содержат версии и ID образа. Сводка доступна через `python3 compare.py examples`.

| Сценарий Docker | StopMS | Код | События | Итог |
|---|---:|---:|---|---|
| graceful | 336 | 0 | READY TERM_RECEIVED EXIT_CLEAN | PASS |
| delayed | 3404 | 137 | READY TERM_RECEIVED | PASS |
| unready | 353 | 0 | TERM_RECEIVED EXIT_CLEAN | PASS |

Во всех трёх случаях OOMKilled=false. Для unready ожидание готовности не входит в StopMS. Пакет проверен в чистом контейнере Debian 12 (установка, справка, удаление). Ubuntu и отдельная ВМ не проверены. Podman отсутствовал, проверена только ошибка недоступности. Образец Podman в testdata синтетический. Реального сравнения движков пока нет. Используется только CLI.

Проверка остановки однопоточного TCP-сервиса под Linux. Клиент отправляет PING с LF, дожидается PONG с LF и держит соединение открытым во время stop. Программа печатает JSON и сохраняет его в reports/. Каждый запуск создаёт отдельный файл с меткой времени UTC.

## Запуск в Linux

Потребуются Go 1.20+, локальные Docker и Podman с доступом к CLI, Bash и Python 3.9+ для вспомогательных скриптов. Запускайте команды от одного пользователя. Для сопоставимости загрузите один и тот же образ в оба хранилища.

```bash
go test ./...
go build -o dockcheck .
docker build -t localhost/dockcheck:dev service
docker save localhost/dockcheck:dev | podman load
./dockcheck check --engine docker --case graceful
./dockcheck check --engine podman --case graceful
DOCKCHECK=./dockcheck bash matrix.sh
python3 compare.py
```

При наличии только Podman используйте `podman build -t localhost/dockcheck:dev service`. Сборка образа выполняется отдельно. Допустимы параметры `--image localhost/dockcheck:dev` и `--out reports`. Используйте доверенный локальный образ. Сравнение выбирает последний файл каждой пары и предупреждает о разных ID образов. Для одной серии используйте пустой каталог отчётов.

| Режим | Условия PASS |
|---|---|
| graceful | PONG, TERM_RECEIVED перед EXIT_CLEAN, код 0 |
| delayed | PONG, TERM_RECEIVED, нет EXIT_CLEAN, код 137, 2500–5000 мс |
| unready | За 5 с нет PONG, затем получены оба события остановки и код 0 |

Для всех режимов обязательны exited, пустая ошибка состояния и OOMKilled=false. Код 137 совместим с SIGKILL. Причина остаётся предположением даже при совпадении времени и событий. Задержка сервиса 8 с, движку даётся 3 с. Время StopMS включает запуск CLI и ожидание его возврата. Допуск выбран для локальной демонстрации. Нагрузка может вызвать расхождение.

Код CLI 0 означает выполнение ожиданий, 1 — расхождение, 2 — ошибку запуска, команд, разбора или записи. В unready таймаут готовности ожидаем. В других режимах он означает расхождение. ReadinessError содержит последнюю сетевую ошибку. Удаление выполняется по полному ID после чтения состояния и последних 30 строк stdout. Отчёт сохраняет выбранные поля inspect без переменных окружения. Если run создал контейнер, но не вернул ID, автоматическая очистка невозможна. Удалённые движки не поддерживаются.

## Проверка и упаковка

```bash
cmake -S service -B build
cmake --build build
ctest --test-dir build --output-on-failure
python3 smoke.py
bash package.sh
sudo dpkg -i dist/dockcheck_0.1.0_amd64.deb
dockcheck check --help
sudo dpkg -r dockcheck
```

Для локальной сборки сервиса нужны Linux, CMake 3.20+ и C++17. smoke.py дважды публикует один порт Docker, проверяет несколько команд в одной записи, фрагментацию, отключение, лимит 64 байта без LF, сигнал при открытом соединении и обновляет обезличенный образец Docker. Для пакета нужны dpkg-deb и нативная сборка на целевой архитектуре. Пакет содержит только Go CLI.

## Разбор сбоя

При отсутствии Podman команда version завершилась с executable file not found. В отчёте ERROR, пустой ContainerID и Snapshot=null. Проверка закончилась до запуска контейнера. В таком случае нужно проверить установку Podman и PATH. Диагностировать доставку SIGTERM по этому отчёту нельзя.

## Инженерные решения

- TCP передаёт поток байтов. LF отделяет команды, а незавершённая строка сохраняется между recv.
- После close номер может достаться другому сокету. Повторный close способен закрыть его. RAII и передача владения при перемещении исключают второго владельца.
- Заблокированный SIGTERM читается через signalfd в poll вместе с сокетами. Молчащий клиент не блокирует обработку сигнала.
- Оболочка в роли PID 1 может не переслать сигнал. Exec-форма ENTRYPOINT запускает сервис напрямую.
- Дедлайн CLI 15 с оставляет движку время на завершение после его собственного таймаута 3 с. Очистка получает отдельные 12 с.
- Сбой команды или неполный inspect даёт ERROR. При исправных командах несовпадение наблюдений с ожиданиями даёт FAIL. Сетевой таймаут сам по себе не локализует причину.

[signalfd](https://man7.org/linux/man-pages/man2/signalfd.2.html) · [Docker stop](https://docs.docker.com/reference/cli/docker/container/stop/) · [Podman stop](https://docs.podman.io/en/latest/markdown/podman-stop.1.html) · [Podman inspect](https://docs.podman.io/en/latest/markdown/podman-container-inspect.1.html)

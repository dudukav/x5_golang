# REST-сервис для управления заказами и историей их статусов

## API

В сервисе реализованы методы для создания и получения заказов, изменения статуса и просмотра истории изменений:

* ```POST /api/v1/orders``` - создание заказа
* ```GET /api/v1/orders``` - получение списка заказов
* ```GET /api/v1/orders/{id}``` - получение заказа по идентификатору
* ```PATCH /api/v1/orders/{id}/status``` - изменение статуса заказа
* ```GET /api/v1/orders/{id}/history``` - получение истории статусов заказа
* ```GET /health``` - проверка доступности сервиса

При создании заказа сервис автоматически:

* получает id из последовательности PostgreSQL
* устанавливает статус ```new```
* рассчитывает общую стоимость заказа
* сохраняет время создания
* добавляет начальный статус в историю

Поддерживаются статусы ```new```, ```processing```, ```completed``` и ```cancelled```

Допустимые переходы:

* ```new → processing```
* ```new → cancelled```
* ```processing → completed```
* ```processing → cancelled```

Статусы ```completed``` и ```cancelled``` являются конечными

Также описаны ошибки:

* ```200``` - успешное получение или изменение
* ```201``` - успешное создание
* ```400``` - некорректные входные данные
* ```404``` - заказ не найден
* ```409``` - недопустимый переход статуса
* ```500``` - внутренняя ошибка сервера

## Кодогенерация

[Контракт OpenAPI](docs/api/openapi.yaml) служит источником типов и маршрутов Chi. Из каталога `hw5`:

```bash
sh docs/api/generate.sh
```

Скрипт использует oapi-codegen v2.6.0 и форматирует результат. Swagger UI доступен по адресу [localhost:8080/swagger/index.html](http://localhost:8080/swagger/index.html), исходный YAML — по адресу [localhost:8080/swagger/openapi.yaml](http://localhost:8080/swagger/openapi.yaml).

## Валидация

Валидация выполняется на уровне HTTP-транспорта и service

HTTP-слой обрабатывает JSON-тело запроса и параметры пути. Некорректный JSON, неизвестное поле или неверный идентификатор возвращают ошибку ```400``` в общем формате API

На уровне service проверяются бизнес-правила:

* заказ должен содержать хотя бы одну позицию
* название позиции не может быть пустым
* количество и цена должны быть положительными
* итоговая стоимость не должна переполнять ```int64```
* идентификатор заказа должен быть положительным
* статус должен входить в список допустимых значений
* изменение статуса должно соответствовать разрешённым переходам

Итоговая стоимость рассчитывается как сумма произведений цены на количество для каждой позиции

## Хранение данных

Рабочий сервис подключается к PostgreSQL через пул `database/sql`. Схема состоит из `orders`, `order_items` и `order_status_history`. Номер заказа выдаёт PostgreSQL. Он сохраняется после перезапуска, а после отката транзакции в последовательности возможны пропуски.

Заказ, его позиции и первая запись истории создаются одной транзакцией. Смена статуса блокирует строку заказа через `SELECT … FOR UPDATE`, проверяет переход и атомарно обновляет заказ и историю. Контекст HTTP-запроса передаётся до SQL. Для каждой операции репозиторий добавляет таймаут.

## Запуск с чистой базой

Понадобятся Go 1.25 или новее, запущенный PostgreSQL и клиент `psql`. Команды выполняются из `hw5`. Для примера используется локальная роль PostgreSQL с именем текущего пользователя и правом создавать базы.

```bash
createdb -h localhost orders
cp .env.example .env
set -a
. ./.env
set +a
psql "$DATABASE_URL" -X -v ON_ERROR_STOP=1 -f migrations/001_orders.up.sql
go build -o bin/orders ./cmd/orders
./bin/orders
```

Если локальное подключение требует другого пользователя или пароля, задайте свой `DATABASE_URL` в `.env`.

| Переменная | Назначение | Значение по умолчанию |
| --- | --- | --- |
| `HTTP_ADDR` | Адрес HTTP-сервера | `:8080` |
| `DATABASE_URL` | Строка подключения к PostgreSQL | Обязательная |
| `DB_TIMEOUT` | Лимит времени на одну операцию БД | `3s` |

При `Ctrl+C` или `SIGTERM` сервис прекращает принимать запросы, ждёт завершения активных до 10 секунд и закрывает пул. В stdout пишутся JSON-логи. Заголовок `X-Request-Id` возвращается в ответе и совпадает с `request_id` в журнале.

Чтобы проверить обратную миграцию, остановите приложение и выполните на отдельной учебной базе:

```bash
psql "$DATABASE_URL" -X -v ON_ERROR_STOP=1 -f migrations/001_orders.down.sql
psql "$DATABASE_URL" -X -v ON_ERROR_STOP=1 -f migrations/001_orders.up.sql
```

Миграция `down` удаляет таблицы сервиса вместе с данными.

## Проверки

```bash
go test ./...
go test -race ./...
go vet ./...
go build ./...
gofmt -l .
golangci-lint run --no-config --default=none --enable=staticcheck
```

Для интеграционных тестов передайте URL отдельной тестовой базы через `TEST_DATABASE_URL`. Роли требуется право создавать схемы. Тесты применяют миграции внутри временной схемы и очищают её после прогона. Без переменной выполняются модульные и API-тесты.

```bash
createdb -h localhost orders_test
export TEST_DATABASE_URL='postgresql://localhost:5432/orders_test?sslmode=disable'
go test -count=1 -coverpkg=./... -coverprofile=coverage.out ./...
go tool cover -func=coverage.out
go test -count=1 -race ./...
```

В [GitHub Actions](../.github/workflows/orders.yml) поднимается отдельный PostgreSQL и запускаются эти проверки. Порог 80% применяется к `internal/model` и `internal/transport`. Сгенерированный адаптер `internal/transport/openapi` участвует в общем отчёте.

[План защиты и команды для демо](docs/DEFENSE.md).

## Пример работы

Создание заказа:

```bash
curl -i -X POST http://localhost:8080/api/v1/orders \
  -H "Content-Type: application/json" \
  -d '{
    "customer": "Alice",
    "items": [
      {
        "name": "Keyboard",
        "quantity": 2,
        "price": 500000
      },
      {
        "name": "Mouse",
        "quantity": 1,
        "price": 100000
      }
    ]
  }'
```

В ответ сервис вернёт созданный заказ с идентификатором, общей стоимостью, текущим статусом и историей:

```json
{
  "id": 1,
  "customer": "Alice",
  "items": [
    {
      "name": "Keyboard",
      "quantity": 2,
      "price": 500000
    },
    {
      "name": "Mouse",
      "quantity": 1,
      "price": 100000
    }
  ],
  "total_price": 1100000,
  "status": "new",
  "created_at": "2026-11-27T12:00:00Z",
  "history": [
    {
      "status": "new",
      "changed_at": "2026-11-27T12:00:00Z"
    }
  ]
}
```

Изменение статуса:

```bash
curl -i -X PATCH http://localhost:8080/api/v1/orders/1/status \
  -H "Content-Type: application/json" \
  -d '{"status":"processing"}'
```

Получение истории статусов:

```bash
curl -i http://localhost:8080/api/v1/orders/1/history
```

Получение списка заказов:

```bash
curl -i http://localhost:8080/api/v1/orders
```

Запрос несуществующего заказа:

```bash
curl -i http://localhost:8080/api/v1/orders/999
```

Сервис вернёт ответ ```404 Not Found```:

```json
{
  "error": "order not found",
  "code": "ORDER_NOT_FOUND"
}
```

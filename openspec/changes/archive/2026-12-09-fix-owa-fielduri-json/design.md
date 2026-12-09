# Design: Исправление OWA JSON FieldURI и заголовков

- `propURI(name string)` возвращает `{"__type": "PropertyUri:#Exchange", "FieldURI": name}` (как в `mail.py`).
- `callService` добавляет `"X-Requested-With: XMLHttpRequest"`, при кодах `302/401/440/449` удаляет cookie-файл, перелогинивается и повторяет запрос 1 раз.
- В `client_test.go` проверяется, что тело `FindItem` содержит `"FieldURI":"Subject"` (без `"item:"`) и заголовок `X-Requested-With: XMLHttpRequest`.

# Specification: local-personal-sources-owa-achat

## ADDED Requirements

### Requirement: Ключ __type первым в каждом JSON-объекте OWA-запроса
Клиент `internal/sources/owa` MUST сериализовать запросы Exchange OWA через типизированные структуры с полем `Type string \`json:"__type"\`` на первой позиции каждого объекта, чтобы удовлетворять требованиям WCF `DataContractJsonSerializer`.

#### Scenario: Сериализация FindItem помещает __type первым ключом
- WHEN вызывается `owa.Client.Recent`
- THEN JSON-тело запроса начинается с `{"__type":"FindItemJsonRequest:#Exchange"` и вложенные объекты `Header`, `Body`, `ItemShape`, `PropertyUri` также начинаются с `{"__type":`

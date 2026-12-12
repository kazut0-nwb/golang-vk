# Catalog Service

Go-сервис хранит фильмы в PostgreSQL и ищет их по словам из названия и имени режиссёра через Redis.

## Docker Compose

Запуск — `docker compose up --build`, остановка — `docker compose down`.
HTTP API доступен на `http://localhost:8080`, gRPC — на `localhost:50051`.
`MOVIE_BASE_URL` задаёт адрес фильм-стенда, `HTTP_ADDR` — адрес HTTP-сервера, `DATABASE_URL` и `REDIS_ADDR` — подключения к PostgreSQL и Redis.

## Веб-поиск и тесты

После запуска через Docker Compose откройте [каталог фильмов](http://localhost:8080/). Введите название фильма или имя режиссёра. Страница результатов показывает карточки фильмов и доступные метаданные. JSON-поиск доступен по адресу `/search?q=...`.

После проброса порта в Kubernetes веб-интерфейс доступен на [localhost:18080](http://localhost:18080/).

[Видео работы поиска на тестовых данных](docs/hw8-search.mp4)

```powershell
go test ./...
go test -coverpkg=./... -coverprofile=coverage.out ./...
go tool cover -func=coverage.out
```

Основные тесты используют фейки и моки. Для проверок с реальным PostgreSQL задайте `TEST_DATABASE_URL` с подключением к тестовой базе, в которой можно создавать схемы. Проверки создают временную схему для каждого теста и удаляют её после выполнения.

## Kubernetes

Создай кластер `kind` один раз и выполни команды из корня репозитория.

```powershell
kind create cluster --name golang-vk
kubectl config use-context kind-golang-vk
docker compose build catalog-service
kind load docker-image catalog-service:hw7 --name golang-vk

kubectl apply -f k8s/config.yaml -f k8s/storage.yaml
kubectl rollout status statefulset/postgres --timeout=3m
kubectl rollout status statefulset/redis --timeout=3m
kubectl apply -f k8s/bootstrap.yaml
kubectl wait --for=condition=complete job/catalog-init --timeout=90m
```

Job применяет миграции, загружает новые фильмы, дополняет метаданными существующие записи и строит индекс Redis.
После `condition met` запусти две реплики и открой доступ к API.

```powershell
kubectl apply -f k8s/catalog.yaml
kubectl rollout status deployment/catalog-service --timeout=3m
kubectl get deployment catalog-service
kubectl port-forward service/catalog-service 18080:8080
```

При `READY 2/2` выполни во втором терминале `curl.exe -fsS "http://localhost:18080/load-movies?from=1&to=1"`.

```json
[{"id":1,"title":"To Rome with Love","year":2012,"director":"Woody Allen"}]
```

Число реплик можно изменить командой `kubectl scale deployment/catalog-service --replicas=3`.
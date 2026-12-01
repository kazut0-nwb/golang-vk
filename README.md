# Catalog Service

Go-сервис хранит фильмы в PostgreSQL и ищет их по словам из названия и имени режиссёра через Redis.

## Docker Compose

Запуск — `docker compose up --build`, остановка — `docker compose down`.
HTTP API доступен на `http://localhost:8080`, gRPC — на `localhost:50051`.
`MOVIE_BASE_URL` задаёт адрес фильм-стенда, `HTTP_ADDR` — адрес HTTP-сервера, `DATABASE_URL` и `REDIS_ADDR` — подключения к PostgreSQL и Redis.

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

Job применяет миграции, загружает недостающие фильмы и строит индекс Redis.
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
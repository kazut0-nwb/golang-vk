FROM golang:1.26-alpine AS build

WORKDIR /src
COPY go.mod go.sum ./
RUN go mod download

COPY . .
RUN CGO_ENABLED=0 go build -trimpath -o /out/catalog-service ./cmd/server

FROM alpine:3.24

RUN apk add --no-cache ca-certificates
COPY --from=build /out/catalog-service /usr/local/bin/catalog-service

USER 65532:65532
EXPOSE 8080 50051
ENTRYPOINT ["/usr/local/bin/catalog-service"]
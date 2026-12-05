FROM golang:1.24-alpine AS build
WORKDIR /src
COPY inventory-api/go.mod inventory-api/go.sum ./inventory-api/
COPY contracts/go.mod contracts/go.sum ./contracts/
COPY reservation/go.mod ./reservation/
WORKDIR /src/inventory-api
RUN go mod download
COPY inventory-api/cmd/ ./cmd/
COPY inventory-api/internal/ ./internal/
COPY inventory-api/migrations/ ./migrations/
COPY contracts/inventory/ ../contracts/inventory/
COPY reservation/ ../reservation/
RUN CGO_ENABLED=0 go build -trimpath -o /bin/app ./cmd/api

FROM alpine:3.22
COPY --from=build /bin/app /app
USER 65532:65532
ENTRYPOINT ["/app"]

FROM golang:1.24-alpine AS build
WORKDIR /src
COPY logistics/go.mod logistics/go.sum ./logistics/
COPY contracts/go.mod contracts/go.sum ./contracts/
COPY reservation/go.mod ./reservation/
WORKDIR /src/logistics
RUN go mod download
COPY logistics/cmd/ ./cmd/
COPY logistics/internal/ ./internal/
COPY contracts/inventory/ ../contracts/inventory/
COPY reservation/ ../reservation/
RUN CGO_ENABLED=0 go build -trimpath -o /bin/api ./cmd/api
RUN CGO_ENABLED=0 go build -trimpath -o /bin/worker ./cmd/worker

FROM alpine:3.22
WORKDIR /app
COPY --from=build /bin/api /bin/worker ./
USER 65532:65532
CMD ["/app/api"]

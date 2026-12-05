FROM golang:1.24-alpine AS build
WORKDIR /src
COPY go.mod ./
COPY cmd/ ./cmd/
COPY internal/ ./internal/
RUN CGO_ENABLED=0 go build -trimpath -o /bin/api ./cmd/api
RUN CGO_ENABLED=0 go build -trimpath -o /bin/worker ./cmd/worker

FROM alpine:3.22
WORKDIR /app
COPY --from=build /bin/api /bin/worker ./
USER 65532:65532
CMD ["/app/api"]

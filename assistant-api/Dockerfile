FROM golang:1.24-alpine AS build
WORKDIR /src
COPY go.mod go.sum ./
RUN go mod download
COPY cmd ./cmd
COPY internal ./internal
RUN CGO_ENABLED=0 go build -trimpath -o /bin/assistant ./cmd/assistant

FROM alpine:3.22
RUN apk add --no-cache tzdata
COPY --from=build /bin/assistant /app
USER 65532:65532
ENTRYPOINT ["/app"]

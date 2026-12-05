FROM golang:1.24-alpine AS build
WORKDIR /src
COPY go.mod ./
COPY cmd/ ./cmd/
COPY internal/ ./internal/
RUN CGO_ENABLED=0 go build -trimpath -o /bin/app ./cmd/api

FROM alpine:3.22
RUN mkdir -p /data && chown 65532:65532 /data
COPY --from=build /bin/app /app
USER 65532:65532
ENTRYPOINT ["/app"]

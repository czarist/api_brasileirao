FROM golang:1.26.12-bookworm AS build
WORKDIR /src
COPY go.mod go.sum ./
RUN go mod download
COPY . .
RUN CGO_ENABLED=0 go build -trimpath -ldflags="-s -w" -o /out/api ./cmd/api \
    && CGO_ENABLED=0 go build -trimpath -ldflags="-s -w" -o /out/worker ./cmd/worker \
    && CGO_ENABLED=0 go build -trimpath -ldflags="-s -w" -o /out/migrate ./cmd/migrate \
    && CGO_ENABLED=0 go build -trimpath -ldflags="-s -w" -o /out/portal ./cmd/portal

FROM golang:1.26.12-bookworm AS test
WORKDIR /src

FROM node:24.24.0-bookworm-slim AS web
WORKDIR /web
COPY web/package.json web/package-lock.json ./
RUN npm ci --no-audit --no-fund
COPY web/ ./
RUN npx ng build

FROM alpine:3.21.3 AS runtime
RUN apk add --no-cache ca-certificates tzdata wget \
    && addgroup -g 65532 -S app \
    && adduser -D -u 65532 -G app -S app
COPY --from=build /out/api /app/api
COPY --from=build /out/worker /app/worker
COPY --from=build /out/migrate /app/migrate
COPY --from=build /out/portal /app/portal
COPY --from=web /web/dist/web/browser /app/web
USER 65532:65532
EXPOSE 8080 8081
ENTRYPOINT ["/app/api"]

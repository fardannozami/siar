FROM oven/bun:1 AS web
WORKDIR /src
COPY web/package.json web/bun.lock ./
RUN bun install --frozen-lockfile
COPY web/ ./
RUN bun run build

FROM golang:1.27.5-alpine AS build
WORKDIR /src
COPY go.mod go.sum ./
RUN go mod download
COPY . .
COPY --from=web /src/dist ./web/dist
RUN CGO_ENABLED=0 go build -trimpath -ldflags="-s -w" -o /siar ./cmd/siar

FROM alpine:3
RUN apk add --no-cache ca-certificates ffmpeg && adduser -D -u 10001 siar && mkdir /data && chown siar /data
COPY --from=build /siar /usr/local/bin/siar
USER siar
EXPOSE 8080
ENTRYPOINT ["siar"]

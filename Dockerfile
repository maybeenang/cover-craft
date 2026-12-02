# syntax=docker/dockerfile:1

FROM node:22-alpine AS web-builder
WORKDIR /src/web
RUN corepack enable
COPY web/package.json web/pnpm-lock.yaml* ./
RUN if [ -f pnpm-lock.yaml ]; then pnpm install --frozen-lockfile; else pnpm install; fi
COPY web/ ./
RUN pnpm run build

FROM golang:1.24-alpine AS go-builder
WORKDIR /src
RUN apk add --no-cache ca-certificates curl unzip \
  && mkdir -p /usr/share/fonts/covercraft \
  && curl -fsSL -o /tmp/pjs.zip https://github.com/tokotype/PlusJakartaSans/releases/download/2.7.1/PlusJakartaSans-2.7.1.zip \
  && unzip -q -j /tmp/pjs.zip 'PlusJakartaSans-2.7.1/ttf/*.ttf' -d /usr/share/fonts/covercraft \
  && rm -f /tmp/pjs.zip
COPY go.mod go.sum* ./
RUN if [ -f go.sum ]; then go mod download; fi
COPY . .
COPY --from=web-builder /src/web/dist ./web/dist
RUN CGO_ENABLED=0 go build -ldflags="-s -w" -o /out/covercraft ./cmd/covercraft

FROM alpine:3.21
RUN apk add --no-cache \
    ca-certificates \
    fontconfig \
    font-inter \
    font-jetbrains-mono \
    libwebp-tools \
    ttf-dejavu \
  && apk add --no-cache \
    -X https://dl-cdn.alpinelinux.org/alpine/edge/testing \
    -X https://dl-cdn.alpinelinux.org/alpine/edge/community \
    resvg
COPY --from=go-builder /usr/share/fonts/covercraft /usr/share/fonts/covercraft
RUN fc-cache -f
COPY --from=go-builder /out/covercraft /usr/local/bin/covercraft

WORKDIR /data
VOLUME ["/data"]
EXPOSE 8080

ENTRYPOINT ["covercraft"]
CMD ["serve", "--addr", ":8080", "--data", "/data"]

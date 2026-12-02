# syntax=docker/dockerfile:1

FROM node:22-alpine AS web-builder
WORKDIR /src/web
ENV COREPACK_ENABLE_DOWNLOAD_PROMPT=0
RUN corepack enable
COPY web/package.json web/pnpm-lock.yaml* web/pnpm-workspace.yaml* ./
RUN if [ -f pnpm-lock.yaml ]; then pnpm install --frozen-lockfile; else pnpm install; fi
COPY web/ ./
RUN pnpm run build

FROM golang:1.24-alpine AS go-builder
WORKDIR /src
COPY go.mod go.sum* ./
RUN if [ -f go.sum ]; then go mod download; fi
COPY . .
RUN rm -rf ./web/dist
COPY --from=web-builder /src/web/dist ./web/dist
RUN CGO_ENABLED=0 go build -ldflags="-s -w" -o /out/covercraft ./cmd/covercraft

FROM alpine:3.23 AS runtime-base
ARG TARGETARCH
ARG RESVG_VERSION=0.50.0

RUN apk add --no-cache \
    ca-certificates \
    fontconfig \
    font-inter \
    font-jetbrains-mono \
    gcompat \
    libgcc \
    libwebp-tools \
    ttf-dejavu \
  && apk add --no-cache --virtual .fetch-deps curl unzip \
  && case "${TARGETARCH:-$(uname -m)}" in \
       amd64|x86_64) RESVG_ARCH="x86_64" ;; \
       arm64|aarch64) RESVG_ARCH="aarch64" ;; \
       *) echo "Unsupported arch: ${TARGETARCH:-$(uname -m)}" >&2; exit 1 ;; \
     esac \
  && curl -fsSL "https://github.com/linebender/resvg/releases/download/v${RESVG_VERSION}/resvg-linux-${RESVG_ARCH}.tar.gz" \
     | tar -xz -C /usr/local/bin resvg \
  && mkdir -p /usr/share/fonts/covercraft \
  && curl -fsSL -o /tmp/pjs.zip https://github.com/tokotype/PlusJakartaSans/releases/download/2.7.1/PlusJakartaSans-2.7.1.zip \
  && unzip -q -j /tmp/pjs.zip 'PlusJakartaSans-2.7.1/ttf/*.ttf' -d /usr/share/fonts/covercraft \
  && rm -f /tmp/pjs.zip \
  && apk del .fetch-deps \
  && fc-cache -f

FROM runtime-base AS runtime
COPY --from=go-builder /out/covercraft /usr/local/bin/covercraft

WORKDIR /data
VOLUME ["/data"]
EXPOSE 8080

ENTRYPOINT ["covercraft"]
CMD ["serve", "--addr", ":8080", "--data", "/data"]

# ============================================================
# 三阶段构建：前端 → 后端 → 非特权最小运行时
# 一条 docker compose up --build 即可完成全部构建与部署
# ============================================================

# ---- Stage 1: 构建前端 ----
FROM node:22-alpine AS frontend-builder

WORKDIR /frontend

# 先拷贝依赖清单，利用 Docker 缓存层
COPY frontend/package.json frontend/package-lock.json ./
RUN npm ci --ignore-scripts && npm rebuild

# 拷贝前端源码并构建静态产物
COPY frontend/ .
ENV NODE_OPTIONS="--max-old-space-size=4096"
RUN npm run build

# ---- Stage 1b: 构建内置可选主题 lumina-plus-clean ----
FROM node:22-alpine AS lumina-builder

WORKDIR /lumina

COPY lumina/package.json lumina/package-lock.json ./
RUN npm ci --ignore-scripts

COPY lumina/ .
RUN npm run build && node scripts/make-preview.mjs

# ---- Stage 2: 构建后端 ----
FROM golang:1.26-alpine AS backend-builder

WORKDIR /src

ARG VERSION=dev
ARG VERSION_HASH=unknown

# 安装 CGO 编译依赖（SQLite 需要 C 编译器）
RUN apk add --no-cache build-base git

# 先拷贝依赖清单，利用 Docker 缓存层
COPY go.mod go.sum ./
RUN go mod download

# 拷贝后端源码（依赖 .dockerignore 排除 .git/node_modules/data）
COPY . .

# 将前端构建产物嵌入后端静态资源目录
COPY --from=frontend-builder /frontend/dist ./web/public/defaultTheme/dist/
COPY --from=frontend-builder /frontend/komari-theme.json ./web/public/defaultTheme/theme.json

# 编译后端二进制（启用 CGO 支持 SQLite，注入版本信息）
ENV CGO_ENABLED=1
RUN go build -trimpath \
    -ldflags "-s -w -X github.com/komari-monitor/komari/utils.CurrentVersion=${VERSION} -X github.com/komari-monitor/komari/utils.VersionHash=${VERSION_HASH}" \
    -o monitor-server .

# ---- Stage 3: 非特权最小运行时镜像 ----
FROM alpine:3.21

ARG CLOUDFLARED_VERSION=2025.2.1
ARG CLOUDFLARED_SHA256=""

WORKDIR /app

RUN apk add --no-cache ca-certificates curl tzdata

# 下载固定版本 cloudflared 客户端（按架构自动选择，校验非空 ELF 及可选 SHA256）
RUN set -eux; \
    apk_arch="$(apk --print-arch)"; \
    case "${apk_arch}" in \
      x86_64) cloudflared_arch="amd64" ;; \
      x86) cloudflared_arch="386" ;; \
      aarch64) cloudflared_arch="arm64" ;; \
      armhf) cloudflared_arch="arm" ;; \
      *) echo "Unsupported arch: ${apk_arch}" >&2; exit 1 ;; \
    esac; \
    url="https://github.com/cloudflare/cloudflared/releases/download/${CLOUDFLARED_VERSION}/cloudflared-linux-${cloudflared_arch}"; \
    curl -fsSL --retry 3 --retry-delay 2 "${url}" -o /usr/local/bin/cloudflared; \
    if [ -n "${CLOUDFLARED_SHA256}" ]; then \
      echo "${CLOUDFLARED_SHA256}  /usr/local/bin/cloudflared" | sha256sum -c -; \
    fi; \
    head -c 4 /usr/local/bin/cloudflared | grep -q $'\x7fELF' || { echo "Downloaded cloudflared is not a valid ELF binary" >&2; exit 1; }; \
    chmod 0755 /usr/local/bin/cloudflared

# 创建非特权运行用户与数据目录
RUN addgroup -g 1000 -S komari && \
    adduser -u 1000 -S komari -G komari && \
    mkdir -p /app/data /app/builtin-themes/lumina-plus-clean && \
    chown -R komari:komari /app

# 拷贝编译好的后端二进制
COPY --from=backend-builder --chown=komari:komari /src/monitor-server /app/monitor-server

# 预置独立可选主题 lumina-plus-clean（启动时同步到 /app/data/theme，不覆盖用户当前启用主题与设置）
COPY --from=lumina-builder --chown=komari:komari /lumina/komari-theme.json /lumina/preview.png /lumina/LICENSE /app/builtin-themes/lumina-plus-clean/
COPY --from=lumina-builder --chown=komari:komari /lumina/dist /app/builtin-themes/lumina-plus-clean/dist

# 拷贝启动入口脚本（强制去除 CRLF，确保 Linux 可执行）
COPY --chown=komari:komari docker-entrypoint.sh /app/docker-entrypoint.sh
RUN sed -i 's/\r$//' /app/docker-entrypoint.sh && chmod 0755 /app/docker-entrypoint.sh

ENV GIN_MODE=release
ENV KOMARI_DB_TYPE=sqlite
ENV KOMARI_DB_FILE=/app/data/monitor.db
ENV KOMARI_LISTEN=0.0.0.0:25774

EXPOSE 25774

USER komari

HEALTHCHECK --interval=30s --timeout=5s --start-period=10s --retries=3 \
  CMD curl -fsS http://127.0.0.1:25774/ping || exit 1

ENTRYPOINT ["/app/docker-entrypoint.sh"]
CMD ["/app/monitor-server", "server"]

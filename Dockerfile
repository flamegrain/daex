# Stage 1: Build Vue 3 Frontend
FROM node:22-alpine AS frontend-builder
WORKDIR /src/frontend
RUN corepack enable
COPY frontend/package.json frontend/pnpm-lock.yaml ./
RUN pnpm install --frozen-lockfile
COPY frontend/ ./
RUN pnpm build

# Stage 2: Build Go Backend with embedded SPA
FROM golang:1.27-alpine AS backend-builder
ARG VERSION=v1.2.1
WORKDIR /src/backend
COPY backend/ ./
COPY --from=frontend-builder /src/backend/internal/webui/dist ./internal/webui/dist
RUN CGO_ENABLED=0 GOOS=linux go build -trimpath -ldflags="-s -w -X main.version=${VERSION}" -o /out/daex .

# Stage 3: Minimal Runtime Image
FROM alpine:3.20
RUN apk add --no-cache ca-certificates curl tzdata
COPY --from=backend-builder /out/daex /usr/local/bin/daex

EXPOSE 9091
ENTRYPOINT ["/usr/local/bin/daex"]
CMD ["-listen", "0.0.0.0:9091", "-allow-system-config"]

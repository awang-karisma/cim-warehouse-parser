# syntax=docker/dockerfile:1

# Multi-stage Dockerfile for Warehouse Parser & Server

# Stage 1: Build SolidJS Frontend with pnpm
FROM node:22-alpine AS frontend-builder
ENV PNPM_HOME="/pnpm"
ENV PATH="$PNPM_HOME:$PATH"
RUN corepack enable

WORKDIR /web

# Copy package manifests and workspace configuration first for layer caching
COPY web/package.json web/pnpm-lock.yaml web/pnpm-workspace.yaml ./

# Leverage BuildKit cache mount to cache pnpm store across builds
RUN --mount=type=cache,id=pnpm,target=/pnpm/store \
    pnpm install --frozen-lockfile

# Copy source code and build frontend production bundle
ARG VITE_POSTHOG_KEY=""
ARG VITE_POSTHOG_HOST=""
ENV VITE_POSTHOG_KEY=${VITE_POSTHOG_KEY} \
    VITE_POSTHOG_HOST=${VITE_POSTHOG_HOST}
COPY web/ ./
# Build metadata shown in the UI (version label, commit, build date).
ARG VERSION=dev
ARG COMMIT=none
ARG DATE=unknown
RUN APP_VERSION="${VERSION}" APP_COMMIT="${COMMIT}" APP_BUILD_DATE="${DATE}" pnpm run build

# Stage 2: Build Go Server
FROM golang:1.27-alpine AS backend-builder
WORKDIR /app
COPY go.mod go.sum ./
RUN go mod download
COPY . ./
# Copy frontend build output into embed path
COPY --from=frontend-builder /web/dist ./cmd/warehouse-server/dist
ARG VERSION=dev
ARG COMMIT=none
ARG DATE=unknown

RUN CGO_ENABLED=0 GOOS=linux go build -tags embed_frontend \
    -ldflags="-s -w \
    -X github.com/awang-karisma/warehouse-parser/pkg/version.Version=${VERSION} \
    -X github.com/awang-karisma/warehouse-parser/pkg/version.Commit=${COMMIT} \
    -X github.com/awang-karisma/warehouse-parser/pkg/version.Date=${DATE}" \
    -o /app/warehouse-server ./cmd/warehouse-server

# Stage 3: Minimal runtime image
FROM alpine:3.21
RUN apk --no-cache add ca-certificates tzdata
WORKDIR /app
RUN ln -s /data /app/data

COPY --from=backend-builder /app/warehouse-server /app/warehouse-server

ENV PORT=8080

VOLUME ["/data"]
EXPOSE 8080

ENTRYPOINT ["/app/warehouse-server"]

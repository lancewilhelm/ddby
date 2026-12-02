# syntax=docker/dockerfile:1

ARG NODE_VERSION=22.22.3
ARG GO_VERSION=1.27

# -------------------------------
# Stage 1: Build Vue 3 + Vite SPA
FROM --platform=$BUILDPLATFORM node:${NODE_VERSION}-slim AS web-build
WORKDIR /src

COPY package.json package-lock.json ./
RUN npm ci

COPY index.html vite.config.js jsconfig.json components.json ./
COPY public ./public
COPY src ./src

RUN npm run build

# -------------------------------
# Stage 2: Compile static Go binary with embedded SPA
FROM --platform=$BUILDPLATFORM golang:${GO_VERSION}-alpine AS go-build
ARG TARGETOS=linux
ARG TARGETARCH
ARG APP_VERSION=dev
WORKDIR /src

RUN apk add --no-cache ca-certificates

COPY go.mod go.sum ./
RUN go mod download

COPY embed_web.go ./
COPY cmd ./cmd
COPY internal ./internal
COPY --from=web-build /src/dist ./dist

RUN CGO_ENABLED=0 GOOS=${TARGETOS} GOARCH=${TARGETARCH} \
  go build -trimpath -ldflags="-s -w -X main.version=${APP_VERSION}" -o /out/ddby ./cmd/ddby

RUN mkdir -p /rootfs/etc /rootfs/app/data /rootfs/tmp && \
  printf 'ddby:x:1001:1001:DDBY:/app:/sbin/nologin\n' > /rootfs/etc/passwd && \
  printf 'ddby:x:1001:\n' > /rootfs/etc/group && \
  chown -R 1001:1001 /rootfs/app && \
  chmod 1777 /rootfs/tmp

# -------------------------------
# Stage 3: Minimal scratch runtime
FROM scratch

COPY --from=go-build /etc/ssl/certs/ca-certificates.crt /etc/ssl/certs/
COPY --from=go-build /rootfs/etc/passwd /etc/passwd
COPY --from=go-build /rootfs/etc/group /etc/group
COPY --from=go-build /rootfs/app /app
COPY --from=go-build /rootfs/tmp /tmp
COPY --from=go-build /out/ddby /app/ddby

WORKDIR /app
ENV HOST=0.0.0.0
ENV PORT=3001
ENV DATABASE_PATH=/app/data/ledger.sqlite
ENV SIMPLEFIN_ACCESS_FILE=/app/data/simplefin-access

VOLUME ["/app/data"]
USER 1001:1001
EXPOSE 3001

ENTRYPOINT ["/app/ddby"]

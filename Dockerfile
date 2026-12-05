# syntax=docker/dockerfile:1
# The pages' script and stylesheet are the same for every platform, so they are built natively.
FROM --platform=$BUILDPLATFORM node:22-alpine AS ui
WORKDIR /src/ui
COPY ui/package.json ui/package-lock.json ./
RUN npm ci
COPY ui/ ./
RUN npm run build

FROM golang:1.26.11-alpine AS build
WORKDIR /src
COPY go.mod go.sum ./
RUN go mod download
COPY . .
COPY --from=ui /src/internal/web/static/ ./internal/web/static/
ARG VERSION=dev
RUN CGO_ENABLED=0 GOOS=linux go build -trimpath -ldflags="-s -w -X main.version=${VERSION}" -o /out/guidehub ./cmd/guidehub \
	&& mkdir -p /out/data

# No shell, no package manager, not root.
FROM gcr.io/distroless/static-debian12:nonroot
COPY --from=build /out/guidehub /usr/local/bin/guidehub
COPY --from=build --chown=65532:65532 /out/data /data
ENV HUB_DATA_DIR=/data \
	HUB_ADDR=:8080 \
	GOMEMLIMIT=200MiB
USER nonroot:nonroot
EXPOSE 8080
VOLUME ["/data"]
HEALTHCHECK --interval=30s --timeout=5s --start-period=10s --retries=3 CMD ["/usr/local/bin/guidehub", "healthcheck"]
ENTRYPOINT ["/usr/local/bin/guidehub"]
CMD ["serve"]

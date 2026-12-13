FROM golang:1.27.2-alpine AS build
WORKDIR /src
COPY pkg/go.mod pkg/go.sum ./pkg/
COPY contracts/gen/im/go.mod contracts/gen/im/go.sum ./contracts/gen/im/
COPY services/marketplace/go.mod services/marketplace/go.sum ./services/marketplace/
WORKDIR /src/services/marketplace
RUN go mod download
COPY pkg/ /src/pkg/
COPY contracts/gen/im/ /src/contracts/gen/im/
COPY services/marketplace/ ./
RUN CGO_ENABLED=0 go build -trimpath -buildvcs=false -ldflags="-s -w -buildid=" -o /out/service ./cmd \
 && TZ=UTC touch -t 200001010000.00 /out /out/service

FROM alpine:3.22
RUN apk add --no-cache ca-certificates tzdata && addgroup -S teamie && adduser -S -G teamie teamie
WORKDIR /app
COPY --from=build /out/ /app/
ARG VERSION=unreleased
ARG COMMIT_SHA=unknown
RUN case "$VERSION" in ""|*[!A-Za-z0-9._+-]*) echo "invalid VERSION" >&2; exit 1;; esac \
 && case "$COMMIT_SHA" in ""|*[!A-Za-z0-9._+-]*) echo "invalid COMMIT_SHA" >&2; exit 1;; esac \
 && printf '{"version":"%s","sha":"%s"}\n' "$VERSION" "$COMMIT_SHA" > /app/build-info.json \
 && chmod 0644 /app/build-info.json \
 && TZ=UTC touch -t 200001010000.00 /app/build-info.json
USER teamie
ENTRYPOINT ["/app/service"]

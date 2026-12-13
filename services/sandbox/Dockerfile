FROM golang:1.27.2-alpine AS build
WORKDIR /src
COPY pkg/go.mod pkg/go.sum ./pkg/
COPY contracts/gen/agent/go.mod contracts/gen/agent/go.sum ./contracts/gen/agent/
COPY services/sandbox/go.mod services/sandbox/go.sum ./services/sandbox/
WORKDIR /src/services/sandbox
RUN go mod download
COPY pkg/ /src/pkg/
COPY contracts/gen/agent/ /src/contracts/gen/agent/
COPY services/sandbox/ ./
RUN CGO_ENABLED=0 go build -trimpath -buildvcs=false -ldflags="-s -w -buildid=" -o /service ./cmd \
 && TZ=UTC touch -t 200001010000.00 /service
RUN CGO_ENABLED=0 go build -trimpath -buildvcs=false -ldflags="-s -w -buildid=" -o /sandboxctl ./cmd/sandboxctl \
 && TZ=UTC touch -t 200001010000.00 /sandboxctl

FROM alpine:3.22
RUN apk add --no-cache ca-certificates tzdata
COPY --from=build /service /app/service
COPY --from=build /sandboxctl /app/sandboxctl
ARG VERSION=unreleased
ARG COMMIT_SHA=unknown
RUN case "$VERSION" in ""|*[!A-Za-z0-9._+-]*) echo "invalid VERSION" >&2; exit 1;; esac \
 && case "$COMMIT_SHA" in ""|*[!A-Za-z0-9._+-]*) echo "invalid COMMIT_SHA" >&2; exit 1;; esac \
 && printf '{"version":"%s","sha":"%s"}\n' "$VERSION" "$COMMIT_SHA" > /app/build-info.json \
 && chmod 0644 /app/build-info.json \
 && TZ=UTC touch -t 200001010000.00 /app/build-info.json
ENTRYPOINT ["/app/service"]

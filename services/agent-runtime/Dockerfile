FROM golang:1.27.2-alpine AS build
WORKDIR /src
COPY pkg/go.mod pkg/go.sum ./pkg/
COPY contracts/gen/im/go.mod contracts/gen/im/go.sum ./contracts/gen/im/
COPY contracts/gen/agent/go.mod contracts/gen/agent/go.sum ./contracts/gen/agent/
COPY services/agent-runtime/go.mod services/agent-runtime/go.sum ./services/agent-runtime/
WORKDIR /src/services/agent-runtime
RUN go mod download
COPY pkg/ /src/pkg/
COPY contracts/gen/im/ /src/contracts/gen/im/
COPY contracts/gen/agent/ /src/contracts/gen/agent/
COPY services/agent-runtime/ ./
RUN CGO_ENABLED=0 go build -trimpath -buildvcs=false -ldflags="-s -w -buildid=" -o /service ./cmd \
 && TZ=UTC touch -t 200001010000.00 /service
RUN CGO_ENABLED=0 go build -trimpath -buildvcs=false -ldflags="-s -w -buildid=" -o /runtimectl ./cmd/runtimectl \
 && TZ=UTC touch -t 200001010000.00 /runtimectl

FROM alpine:3.22
RUN apk add --no-cache ca-certificates tzdata && addgroup -S teamie && adduser -S -G teamie teamie
COPY --from=build /service /app/service
COPY --from=build /runtimectl /app/runtimectl
ARG VERSION=unreleased
ARG COMMIT_SHA=unknown
RUN case "$VERSION" in ""|*[!A-Za-z0-9._+-]*) echo "invalid VERSION" >&2; exit 1;; esac \
 && case "$COMMIT_SHA" in ""|*[!A-Za-z0-9._+-]*) echo "invalid COMMIT_SHA" >&2; exit 1;; esac \
 && printf '{"version":"%s","sha":"%s"}\n' "$VERSION" "$COMMIT_SHA" > /app/build-info.json \
 && chmod 0644 /app/build-info.json \
 && TZ=UTC touch -t 200001010000.00 /app/build-info.json
USER teamie
ENTRYPOINT ["/app/service"]

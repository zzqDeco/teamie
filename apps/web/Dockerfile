FROM node:24-alpine AS build
WORKDIR /workspace/apps/web
COPY apps/web/package*.json ./
RUN npm ci
COPY apps/web/ ./
COPY packages/api-client/ /workspace/packages/api-client/
RUN npm run build && TZ=UTC find dist -exec touch -t 200001010000.00 {} +
FROM nginx:1.28-alpine
COPY apps/web/nginx.conf /etc/nginx/conf.d/default.conf
COPY --from=build /workspace/apps/web/dist /usr/share/nginx/html
ARG VERSION=development
ARG COMMIT_SHA=unknown
RUN case "$VERSION" in ""|*[!A-Za-z0-9._+-]*) echo "invalid VERSION" >&2; exit 1;; esac \
 && case "$COMMIT_SHA" in ""|*[!A-Za-z0-9._+-]*) echo "invalid COMMIT_SHA" >&2; exit 1;; esac \
 && printf '{"version":"%s","sha":"%s"}\n' "$VERSION" "$COMMIT_SHA" > /usr/share/nginx/html/version.json \
 && chmod 0644 /usr/share/nginx/html/version.json \
 && TZ=UTC touch -t 200001010000.00 /usr/share/nginx/html/version.json
LABEL org.opencontainers.image.version=$VERSION org.opencontainers.image.revision=$COMMIT_SHA
EXPOSE 80
HEALTHCHECK --interval=30s --timeout=3s CMD wget -qO- http://127.0.0.1/healthz || exit 1

FROM node:24-alpine AS build
WORKDIR /workspace/apps/web
COPY apps/web/package*.json ./
RUN npm ci
COPY apps/web/ ./
COPY packages/api-client/ /workspace/packages/api-client/
RUN npm run build && node -e 'const c=require("crypto"),f=require("fs"),p=require("path"),base=946684800;(function walk(d){for(const e of f.readdirSync(d,{withFileTypes:true})){const fp=p.join(d,e.name);if(e.isDirectory()){walk(fp);f.utimesSync(fp,base,base)}else{const h=c.createHash("sha256").update(f.readFileSync(fp)).digest().readUInt32BE(0)%630720000;f.utimesSync(fp,base+h,base+h)}}})("dist");f.utimesSync("dist",base,base)'
FROM nginx:1.28-alpine
COPY apps/web/nginx.conf /etc/nginx/conf.d/default.conf
COPY --from=build /workspace/apps/web/dist /usr/share/nginx/html
ARG VERSION=development
ARG COMMIT_SHA=unknown
RUN case "$VERSION" in ""|*[!A-Za-z0-9._+-]*) echo "invalid VERSION" >&2; exit 1;; esac \
 && case "$COMMIT_SHA" in ""|*[!A-Za-z0-9._+-]*) echo "invalid COMMIT_SHA" >&2; exit 1;; esac \
 && printf '{"version":"%s","sha":"%s"}\n' "$VERSION" "$COMMIT_SHA" > /usr/share/nginx/html/version.json \
 && chmod 0644 /usr/share/nginx/html/version.json
LABEL org.opencontainers.image.version=$VERSION org.opencontainers.image.revision=$COMMIT_SHA
EXPOSE 80
HEALTHCHECK --interval=30s --timeout=3s CMD wget -qO- http://127.0.0.1/healthz || exit 1

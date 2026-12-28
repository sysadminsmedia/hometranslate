FROM node:24-alpine AS web
WORKDIR /web
RUN npm install -g pnpm@10
COPY web/package.json web/pnpm-lock.yaml ./
RUN pnpm install --frozen-lockfile
COPY web .
RUN pnpm build

FROM golang:1.26-alpine AS go
WORKDIR /src
COPY go.mod go.sum ./
RUN go mod download
COPY . .
COPY --from=web /web/dist web/dist
RUN CGO_ENABLED=0 go build -trimpath -ldflags="-s -w" -o /hometranslate .

# Runs build scripts from translated repositories. It gets no configuration, no
# credentials and no route to the database; see compose.yaml.
FROM node:24-alpine AS builder
RUN apk add --no-cache bash git chromium font-noto && npm install -g pnpm@10 && mkdir /builds && chown 1000:1000 /builds
COPY --from=go /hometranslate /usr/local/bin/hometranslate
COPY bridge /tools/bridge
COPY preview /tools/preview
RUN cd /tools/preview && pnpm install --frozen-lockfile --prod
ENV HT_CHROMIUM=/usr/bin/chromium
# Root, so that it can run each project's scripts as a user of their own. It only
# needs the capabilities listed in compose.yaml, and the scripts get none.
VOLUME /builds
ENTRYPOINT ["hometranslate", "-build-worker", "/builds", "-tools", "/tools"]

FROM alpine:3.23 AS server
RUN apk add --no-cache git ca-certificates && adduser -D -u 1000 ht && mkdir /data /builds && chown ht:ht /data /builds
COPY --from=go /hometranslate /usr/local/bin/hometranslate
COPY projects /projects
USER 1000:1000
VOLUME /data /builds
EXPOSE 8080
HEALTHCHECK CMD wget -qO- http://127.0.0.1:8080/healthz || exit 1
ENV DATA_DIR=/data BUILDS_DIR=/builds PROJECTS_DIR=/projects
ENTRYPOINT ["hometranslate"]

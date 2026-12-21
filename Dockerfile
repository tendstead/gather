# Build compatible Go 1.26 source with the patched 1.26 toolchain.
FROM golang:1.26.11 AS go-tools
# Tests validate real local media with the same FFmpeg/ffprobe protocol as runtime.
RUN apt-get update && apt-get install -y --no-install-recommends ffmpeg && \
    rm -rf /var/lib/apt/lists/*

FROM node:24.22.2-alpine3.23 AS web
WORKDIR /src/web
COPY web/package*.json ./
COPY web/scripts/ scripts/
RUN npm ci
COPY web/ ./
COPY scripts/licenses.mjs /src/scripts/licenses.mjs
COPY LICENSE NOTICE /src/
RUN node /src/scripts/licenses.mjs && npm run build

FROM golang:1.26.11 AS server
WORKDIR /src
ENV GOTOOLCHAIN=local
COPY go.mod go.sum ./
RUN go mod download
COPY cmd/ cmd/
COPY internal/ internal/
COPY --from=web /src/web/build/ cmd/server/static/
COPY scripts/go-notices.sh /tmp/go-notices.sh
RUN sh /tmp/go-notices.sh >> cmd/server/static/third-party-notices.txt && \
    CGO_ENABLED=0 go build -trimpath -ldflags="-s -w" -o /gather ./cmd/server

FROM denoland/deno:alpine-2.9.8 AS deno
FROM debian:trixie-slim@sha256:a72b4433de1cf7d6bae0c4cee74d0547f58601a643b3375f070c51600d63b6b2 AS runtime-tools
RUN apt-get update && apt-get install -y --no-install-recommends ca-certificates tzdata ffmpeg python3 wget && \
    rm -rf /var/lib/apt/lists/* && \
    groupadd -g 10001 gather && useradd -u 10001 -g gather -M -d /data -s /usr/sbin/nologin gather && \
    mkdir -p /data /tools /tmp/gather /opt/gather /app/licenses && \
    chown -R gather:gather /data /tools /tmp/gather
COPY --from=deno /bin/deno /usr/local/bin/deno
# Official Python zipapp, verified against a reviewed, pinned release digest.
ADD https://github.com/yt-dlp/yt-dlp/releases/download/2026.10.26/yt-dlp /opt/gather/yt-dlp
RUN echo "e51e69e89489f199530f13d32a4342da3ddb2cf34842f364603a066db05afbf3  /opt/gather/yt-dlp" | sha256sum -c - && chmod 755 /opt/gather/yt-dlp
COPY scripts/image-notices.sh /tmp/image-notices.sh
RUN sh /tmp/image-notices.sh && rm /tmp/image-notices.sh && \
    ffmpeg -version && ffprobe -version && python3 --version && deno --version && /opt/gather/yt-dlp --version

FROM runtime-tools AS runtime
COPY --from=server /gather /app/gather
COPY --from=server /src/cmd/server/static/third-party-notices.txt /app/licenses/
COPY LICENSE NOTICE /app/
USER 10001:10001
ENV PORT=8080 BIND_ADDR=0.0.0.0 DATA_DIR=/data TMP_DIR=/tmp/gather TOOLS_DIR=/tools \
    YTDLP_BOOTSTRAP=/opt/gather/yt-dlp HOME=/data
EXPOSE 8080
HEALTHCHECK --interval=10s --timeout=4s --start-period=20s CMD ["/app/gather", "--healthcheck"]
ENTRYPOINT ["/app/gather"]

# Versions are the ones used in development; change the checksum with the version.
FROM golang:1.27.5-bookworm AS build
WORKDIR /src
COPY go.mod go.sum ./
RUN go mod download
COPY cmd ./cmd
COPY internal ./internal
RUN CGO_ENABLED=0 go build -trimpath -ldflags="-s -w" -o /clipparr ./cmd/clipparr

FROM debian:bookworm-slim
ARG YTDLP_VERSION=2026.12.12
ARG YTDLP_SHA256=57fb976d662123be366065e364f0f4a8924007c2988c7b1ca3b309201333cc7a
ARG DENO_VERSION=2.9.10
ARG DENO_SHA256=8ce63c0f2940d01c56d01c24669876398f2308ace98791f0648e882e09cb2b63

RUN apt-get update \
 && apt-get install -y --no-install-recommends ca-certificates curl ffmpeg tzdata unzip \
 && rm -rf /var/lib/apt/lists/*

RUN curl -fsSL -o /usr/local/bin/yt-dlp \
      "https://github.com/yt-dlp/yt-dlp/releases/download/${YTDLP_VERSION}/yt-dlp_linux" \
 && echo "${YTDLP_SHA256}  /usr/local/bin/yt-dlp" | sha256sum -c - \
 && chmod 755 /usr/local/bin/yt-dlp \
 && curl -fsSL -o /tmp/deno.zip \
      "https://github.com/denoland/deno/releases/download/v${DENO_VERSION}/deno-x86_64-unknown-linux-gnu.zip" \
 && echo "${DENO_SHA256}  /tmp/deno.zip" | sha256sum -c - \
 && unzip -q /tmp/deno.zip -d /usr/local/bin \
 && rm /tmp/deno.zip

COPY --from=build /clipparr /usr/local/bin/clipparr

# The user has no home folder, and yt-dlp and Deno need somewhere to cache.
ENV HOME=/tmp \
    PORT=7979 \
    CONFIG_DIR=/config \
    VIDEOS_DIR=/library/videos \
    CONCERTS_DIR=/library/concerts

USER 1000:1000
EXPOSE 7979

HEALTHCHECK --interval=30s --timeout=5s --start-period=10s \
  CMD base="${BASE_PATH#/}"; base="${base%/}"; curl -fsS "http://127.0.0.1:${PORT}/${base:+$base/}health" || exit 1

ENTRYPOINT ["clipparr"]

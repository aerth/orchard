FROM debian:trixie-slim@sha256:faa19aad47c2bab02ff384beff2e98af8a452d6a089015a639b502e123d48979 AS builder

ARG GO_VERSION=1.27.5

RUN apt-get update \
    && apt-get install -y --no-install-recommends \
        build-essential \
        git \
        curl \
        ca-certificates \
        libsqlite3-dev \
    && rm -rf /var/lib/apt/lists/*

ENV PATH="/usr/local/go/bin:${PATH}"
RUN curl -fsSL "https://go.dev/dl/go${GO_VERSION}.linux-$(dpkg --print-architecture).tar.gz" \
    | tar -xz -C /usr/local && \
  ln -s /usr/local/go/bin/* /usr/local/bin/

WORKDIR /src

COPY go.mod go.sum ./
RUN --mount=type=cache,target=/go/pkg/mod go mod download

COPY . .

RUN --mount=type=cache,target=/go/pkg/mod \
    --mount=type=cache,target=/root/.cache/go-build \
  make build

FROM debian:trixie-slim@sha256:faa19aad47c2bab02ff384beff2e98af8a452d6a089015a639b502e123d48979 as orchard

LABEL org.opencontainers.image.title="orchard" \
      org.opencontainers.image.description="orchard-io: stdin/stdout AI agent CLI for orchard" \
      org.opencontainers.image.source="https://github.com/aerth/orchard"

RUN apt-get update \
    && apt-get install -y --no-install-recommends \
    bash \
    binutils \
    build-essential \
    curl \
    wget \
    sqlite3 \
    file \
    uuid-runtime \
    man-db \
    python3 \
    libsqlite3-dev \
    bat \
    gum \
    procps \
    git \
    jq \
    yq \
    less \
    tmux \
    net-tools \
    rsync \
    gawk \
	bsdgames \
	iproute2 \
    && apt-get clean \
    && rm -rf /var/lib/apt/lists/* \
    && ln -s /usr/bin/batcat /usr/local/bin/bat

RUN groupadd --gid 1000 username \
    && useradd --create-home --uid 1000 --gid 1000 username \
    && mkdir -p /src \
    && chown -R 1000:1000 /src /home/username

COPY --from=builder /usr/local/go /usr/local/go
ENV PATH="/usr/local/go/bin:${PATH}"
COPY --chown=1000:1000 --from=builder /src/bin/orchard-io /usr/local/bin/orchard-io
COPY --chown=1000:1000 ./tmp/otools /home/username/src/otools

USER 1000:1000
ENV HOME=/home/username
ENV ORCHARD_TOOLS=/home/username/src/otools
ENV ORCHARD_DB=/home/username/.local/state/orchard/orchard.db
VOLUME /home/username/.local/state/orchard
VOLUME /home/username/src/otools
WORKDIR /src
ENTRYPOINT ["/usr/local/bin/orchard-io"]

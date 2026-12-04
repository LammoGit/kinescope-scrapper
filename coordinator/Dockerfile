FROM golang:1.27.4-alpine3.24 AS gobuild
WORKDIR /app

ARG GO_TAGS=""

COPY coordinator/go.mod coordinator/go.sum ./
RUN go mod download

COPY coordinator/ .
RUN CGO_ENABLED=0 go build -v -tags="${GO_TAGS}" -o /usr/local/bin/app ./cmd/coordinator

FROM python:3.12-slim-bookworm AS pythonbuild
WORKDIR /app

RUN apt-get update && apt-get install -y --no-install-recommends \
    binutils \
    gcc \
    libc6-dev \
    libffi-dev \
    && rm -rf /var/lib/apt/lists/*

COPY agent/ .
RUN pip install --no-cache-dir -r requirements.txt pyinstaller

RUN pyinstaller --onefile --name=agent --distpath=/usr/local/bin main.py

FROM debian:bookworm-slim
WORKDIR /app

# The agent is a glibc binary built by PyInstaller, so the runtime image must
# provide glibc as well. Alpine/musl cannot execute it.
RUN apt-get update \
    && apt-get install -y --no-install-recommends openssh-client ca-certificates \
    && rm -rf /var/lib/apt/lists/* \
    && mkdir -p /root/.ssh \
    && ssh-keygen -t ed25519 -f "/root/.ssh/id_ed25519" -N ""

COPY --from=pythonbuild /usr/local/bin/agent .
COPY --from=gobuild /usr/local/bin/app .

ENTRYPOINT ["./app"]

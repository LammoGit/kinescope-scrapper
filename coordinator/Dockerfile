FROM golang:1.27.4-alpine3.24 AS gobuild
WORKDIR /app

ARG GO_TAGS=""

COPY coordinator/go.mod coordinator/go.sum ./
RUN go mod download

COPY coordinator/ .
RUN CGO_ENABLED=0 go build -v -tags="${GO_TAGS}" -o /usr/local/bin/app ./cmd/coordinator

FROM alpine:3.24
WORKDIR /app

RUN apk add --no-cache \
    ansible \
    bash \
    ca-certificates \
    openssh \
    py3-pip \
    python3 \
    sshpass \
    && mkdir -p /root/.ssh /keys \
    && ssh-keygen -t ed25519 -f /root/.ssh/id_ed25519 -N "" -q

COPY --from=gobuild /usr/local/bin/app .

ENTRYPOINT ["./app"]

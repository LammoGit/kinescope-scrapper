#!/bin/sh
set -eu

cert_dir="${KFARM_CERT_DIR:-/etc/nginx/certs}"
cert="$cert_dir/cert.crt"
key="$cert_dir/cert.key"

mkdir -p "$cert_dir"
if [ -s "$cert" ] && [ -s "$key" ]; then
  echo "kfarm: using existing certificate $cert"
  exit 0
fi

domain="${DOMAIN:-localhost}"

host_of_url() {
  value="$1"
  value="${value#*://}"
  value="${value%%/*}"
  value="${value%%:*}"
  printf '%s' "$value"
}

names=""
add_name() {
  host="$1"
  [ -z "$host" ] && return
  case "$host" in
    *[!0-9.]*) names="${names}${names:+,}DNS:$host" ;;
    *) names="${names}${names:+,}IP:$host" ;;
  esac
}

add_name "$domain"
if [ -n "${COORDINATOR_PUBLIC_URL:-}" ]; then
  add_name "$(host_of_url "$COORDINATOR_PUBLIC_URL")"
fi
if [ -n "${S3_SERVER_URL:-}" ]; then
  add_name "$(host_of_url "$S3_SERVER_URL")"
fi
add_name "localhost"
add_name "127.0.0.1"
add_name "gateway"
if [ -n "${KFARM_CERT_SANS:-}" ]; then
  names="$KFARM_CERT_SANS"
fi

echo "kfarm: generating self-signed certificate for $domain"
openssl req -x509 -nodes -newkey rsa:2048 -sha256 -days 825 \
  -keyout "$key" -out "$cert" \
  -subj "/CN=$domain" \
  -addext "subjectAltName=$names"
chmod 0644 "$cert"
chmod 0600 "$key"

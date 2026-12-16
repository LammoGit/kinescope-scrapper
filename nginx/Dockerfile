FROM nginx:1.27-alpine
RUN apk add --no-cache openssl
COPY nginx.conf /etc/nginx/templates/default.conf.template
COPY entrypoint-cert.sh /docker-entrypoint.d/40-kfarm-cert.sh
RUN chmod 0755 /docker-entrypoint.d/40-kfarm-cert.sh

FROM golang:1.27-alpine AS builder

ARG VERSION=dev

WORKDIR /src
COPY go.mod go.sum ./
RUN go mod download

COPY . .
RUN CGO_ENABLED=0 go build -trimpath -ldflags "-s -w -X main.version=${VERSION}" -o /out/posta-tpl ./cmd/posta-tpl

FROM alpine:3.21

ARG VERSION=dev
ARG COMMIT=unknown

LABEL org.opencontainers.image.title="posta-tpl" \
      org.opencontainers.image.description="Keep Posta email templates in a folder and sync them with a workspace" \
      org.opencontainers.image.licenses="Apache-2.0" \
      org.opencontainers.image.authors="Jonas Kaninda" \
      org.opencontainers.image.version="${VERSION}" \
      org.opencontainers.image.source="https://github.com/goposta/posta-tpl" \
      org.opencontainers.image.revision="${COMMIT}"

RUN apk add --no-cache ca-certificates \
    && addgroup -S posta && adduser -S posta -G posta

COPY --from=builder /out/posta-tpl /usr/local/bin/posta-tpl
COPY LICENSE /usr/share/doc/posta-tpl/

USER posta
WORKDIR /templates

ENTRYPOINT ["posta-tpl"]
CMD ["plan"]

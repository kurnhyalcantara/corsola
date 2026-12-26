FROM golang:1.26.1-alpine AS build
WORKDIR /src

COPY go.mod go.sum ./
RUN --mount=type=cache,target=/go/pkg/mod go mod download

COPY cmd cmd
COPY config config
COPY container container
COPY internal internal

ARG BUILD_VERSION=dev
ARG BUILD_COMMIT=none
ARG BUILD_DATE=unknown
RUN --mount=type=cache,target=/go/pkg/mod --mount=type=cache,target=/root/.cache/go-build \
	CGO_ENABLED=0 go build -trimpath \
	-ldflags "-s -w -X main.buildVersion=${BUILD_VERSION} -X main.buildCommit=${BUILD_COMMIT} -X main.buildDate=${BUILD_DATE}" \
	-o /out/corsola ./cmd/server

FROM alpine:3.23
RUN apk add --no-cache ca-certificates tzdata && adduser -D -H -u 10001 corsola
COPY --from=build /out/corsola /usr/local/bin/corsola
USER corsola
EXPOSE 8080 9090 9100
ENTRYPOINT ["corsola"]
CMD ["serve", "--config", "/etc/corsola/config.yaml"]

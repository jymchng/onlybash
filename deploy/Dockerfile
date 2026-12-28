# Multi-stage build for the OnlyBash server.
FROM golang:1.26-alpine AS build
WORKDIR /src
COPY go.mod go.sum ./
RUN go mod download
COPY . .
ARG VERSION=dev
RUN CGO_ENABLED=0 go build -trimpath \
    -ldflags "-s -w -X main.version=${VERSION}" \
    -o /out/onlybash ./cmd/onlybash

# The agent works with a shell and git; add here what your projects need.
FROM alpine:3.22
RUN apk add --no-cache bash ca-certificates git && \
    adduser -D -u 65532 onlybash && install -d -o onlybash -g onlybash /data
COPY --from=build /out/onlybash /usr/local/bin/onlybash
USER onlybash
EXPOSE 8080
ENV ONLYBASH_API_ADDR=:8080 \
    ONLYBASH_DATA_DIR=/data
VOLUME ["/data"]
ENTRYPOINT ["/usr/local/bin/onlybash"]
CMD ["server"]

# syntax=docker/dockerfile:1

FROM golang:1.27.4-alpine AS build
WORKDIR /src
ENV CGO_ENABLED=0

COPY go.mod go.sum ./
RUN --mount=type=cache,target=/go/pkg/mod \
    go mod download

COPY . .
RUN --mount=type=cache,target=/go/pkg/mod \
    --mount=type=cache,target=/root/.cache/go-build \
    go build -trimpath -ldflags="-s -w" -o /out/tgproxy .

FROM gcr.io/distroless/static-debian12:nonroot
COPY --from=build /out/tgproxy /usr/local/bin/tgproxy
USER nonroot:nonroot
EXPOSE 443
ENTRYPOINT ["/usr/local/bin/tgproxy"]

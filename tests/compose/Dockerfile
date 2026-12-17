# syntax=docker/dockerfile:1
FROM golang:1.27.4-bookworm AS build
WORKDIR /src
COPY go.mod go.sum ./
RUN go mod download
COPY . .
RUN CGO_ENABLED=0 go build -trimpath -o /out/control-plane ./cmd/control-plane \
    && CGO_ENABLED=0 go build -trimpath -o /out/agent-worker ./cmd/agent-worker \
    && CGO_ENABLED=0 go build -trimpath -o /out/environment-worker ./cmd/environment-worker \
    && CGO_ENABLED=0 go build -trimpath -o /out/compose-probe ./tests/compose/probe

FROM alpine:3.20.3 AS control-plane
RUN apk add --no-cache ca-certificates
COPY --from=build /out/control-plane /control-plane
ENTRYPOINT ["/control-plane"]

FROM alpine:3.20.3 AS agent-worker
RUN apk add --no-cache ca-certificates git
COPY --from=build /out/agent-worker /agent-worker
ENTRYPOINT ["/agent-worker"]

FROM alpine:3.20.3 AS environment-worker
COPY --from=build /out/environment-worker /environment-worker
ENTRYPOINT ["/environment-worker"]

FROM golang:1.27.4-bookworm AS probe
COPY --from=build /out/compose-probe /compose-probe
ENTRYPOINT ["/compose-probe"]

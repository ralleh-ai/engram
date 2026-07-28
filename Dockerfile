# syntax=docker/dockerfile:1

FROM golang:1.26-bookworm AS build
WORKDIR /src
COPY go.mod go.sum ./
RUN go mod download
COPY . .
RUN CGO_ENABLED=0 go build -o /out/rmemd ./cmd/rmemd \
 && CGO_ENABLED=0 go build -o /out/rmemctl ./cmd/rmemctl

FROM gcr.io/distroless/static-debian12:nonroot
WORKDIR /app
COPY --from=build /out/rmemd /usr/local/bin/rmemd
COPY --from=build /out/rmemctl /usr/local/bin/rmemctl
COPY configs/example.yaml /etc/rmem/rmem.yaml
EXPOSE 8787
USER nonroot:nonroot
ENTRYPOINT ["/usr/local/bin/rmemd", "--config", "/etc/rmem/rmem.yaml"]

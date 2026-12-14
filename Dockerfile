# syntax=docker/dockerfile:1
# Spelunky 2's own online stack (lobby rendezvous + Nintendo token check) for the Switch build.
# Plain HTTP inside the pod network — Traefik terminates the guest's TLS for the
# x.spelunky2.net name, the same arrangement as platforms/switch/games/klei, servers/t17 and
# the Among Us front.
FROM --platform=$BUILDPLATFORM golang:1.26-alpine@sha256:d8fb4fff81351d1107e8cf6e1e542e556dcb78bb55e70631c65813e4a4e685dd AS build
ARG TARGETOS TARGETARCH
WORKDIR /src
COPY go.mod go.sum ./
RUN go mod download
COPY . .
RUN CGO_ENABLED=0 GOOS=$TARGETOS GOARCH=$TARGETARCH go build -trimpath -buildvcs=false -ldflags="-s -w" -o /out/spelunky2d ./cmd/spelunky2d

FROM gcr.io/distroless/static@sha256:4c2cd1dee442c9a99924a378c7c126fac8fef14771579ef567c3f2bdd7a5122a
COPY --from=build /out/spelunky2d /spelunky2d
USER nonroot:nonroot
EXPOSE 22660 22661
ENTRYPOINT ["/spelunky2d"]

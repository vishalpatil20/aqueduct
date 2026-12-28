# syntax=docker/dockerfile:1

FROM golang:1.27.5 AS builder

ARG APP_NAME=aqueduct
ARG VERSION=dev
ARG COMMIT=none
ARG BUILD_DATE=unknown

WORKDIR /src

COPY go.mod go.sum ./
RUN go mod download

COPY . .

RUN CGO_ENABLED=0 GOOS=linux GOARCH=amd64 go build \
    -trimpath \
    -ldflags "-s -w -X github.com/vishalpatil20/${APP_NAME}/internal/version.Version=${VERSION} -X github.com/vishalpatil20/${APP_NAME}/internal/version.Commit=${COMMIT} -X github.com/vishalpatil20/${APP_NAME}/internal/version.BuildDate=${BUILD_DATE}" \
    -o /out/aqueduct ./cmd/aqueduct

RUN CGO_ENABLED=0 GOOS=linux GOARCH=amd64 go build \
    -trimpath \
    -ldflags "-s -w" \
    -o /out/migrate ./cmd/migrate

# Pinned to OCI index digest of gcr.io/distroless/static-debian12:nonroot
FROM gcr.io/distroless/static-debian12@sha256:afa5c872c891853ca7fcf1f12c3edb23f7eeef36189728842dd51042ff57f7ab

COPY --from=builder /out/aqueduct /aqueduct
COPY --from=builder /out/migrate /migrate

EXPOSE 8080 9090

USER nonroot:nonroot

ENTRYPOINT ["/aqueduct"]

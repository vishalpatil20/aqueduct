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

# NOTE: In phase 5, replace tag with digest printed by:
#   docker buildx imagetools inspect gcr.io/distroless/static-debian12:nonroot
# See VISHAL_CHECKLIST.md (requires Docker daemon access).
FROM gcr.io/distroless/static-debian12:nonroot

COPY --from=builder /out/aqueduct /aqueduct
COPY --from=builder /out/migrate /migrate

EXPOSE 8080 9090

USER nonroot:nonroot

ENTRYPOINT ["/aqueduct"]

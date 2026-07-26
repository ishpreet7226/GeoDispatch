# deployments/docker/Dockerfile
# Generic Multi-stage build for GeoDispatch services

FROM golang:alpine AS builder
ARG SERVICE_NAME
WORKDIR /app

COPY go.mod go.sum ./
RUN go mod download

COPY . .

RUN CGO_ENABLED=0 GOOS=linux go build -ldflags="-s -w" -o /service ./cmd/${SERVICE_NAME}

FROM gcr.io/distroless/static:nonroot
COPY --from=builder /service /service

USER nonroot:nonroot
ENTRYPOINT ["/service"]

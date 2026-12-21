FROM golang:1.27.4-alpine AS build
WORKDIR /src
COPY go.mod go.sum ./
RUN go mod download
COPY cmd ./cmd
COPY internal ./internal
RUN CGO_ENABLED=0 go build -trimpath -o /iot-api ./cmd/api

FROM scratch
WORKDIR /app
COPY --from=build /iot-api ./iot-api
COPY openapi.yaml ./openapi.yaml
USER 65532:65532
EXPOSE 8080
ENTRYPOINT ["/app/iot-api"]

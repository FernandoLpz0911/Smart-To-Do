FROM golang:1.27-alpine AS build
WORKDIR /src
COPY go.mod go.sum ./
RUN go mod download
COPY . .
RUN CGO_ENABLED=0 go build -o /out/server ./cmd/server

FROM alpine:3.20
RUN apk add --no-cache tzdata
COPY --from=build /out/server /server
# No ADDR is set, so a host that supplies PORT (Render, Fly) is honored; it falls
# back to :8080 otherwise. docker-compose sets ADDR itself.
EXPOSE 8080
ENTRYPOINT ["/server"]

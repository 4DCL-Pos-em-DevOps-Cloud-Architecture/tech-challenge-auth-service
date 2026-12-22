FROM golang:1.27.5-alpine AS builder
WORKDIR /src
RUN apk add --no-cache ca-certificates
COPY go.mod go.sum ./
RUN go mod download
COPY . .
RUN CGO_ENABLED=0 GOOS=linux go build -trimpath -ldflags="-s -w" -o /out/auth-service .

# Distroless "static": só o binário, certificados CA e tzdata, sem shell nem
# gerenciador de pacotes (menos superfície de ataque e de CVEs). O binário Go
# é estático (CGO_ENABLED=0). A tag :nonroot já roda como usuário sem
# privilégios (UID 65532).
FROM gcr.io/distroless/static-debian13:nonroot
WORKDIR /app
COPY --from=builder /out/auth-service /usr/local/bin/auth-service
EXPOSE 8001
USER nonroot:nonroot

ENTRYPOINT ["/usr/local/bin/auth-service"]

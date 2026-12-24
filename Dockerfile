# Standalone bank-tx HTTP API + web UI (cmd/bank-tx-api).
# Build:  docker build -t bank-tx-api .
# Run:    docker run --rm -p 8080:8080 bank-tx-api
# Deploy: gcloud run deploy bank-tx-api --source . --region <region>

FROM golang:1.23 AS build
WORKDIR /src
COPY go.mod go.sum ./
RUN go mod download
COPY . .
RUN CGO_ENABLED=0 GOOS=linux go build -trimpath -ldflags="-s -w" -o /out/bank-tx-api ./cmd/bank-tx-api

FROM gcr.io/distroless/static-debian12:nonroot
COPY --from=build /out/bank-tx-api /bank-tx-api
ENV PORT=8080
EXPOSE 8080
USER nonroot:nonroot
ENTRYPOINT ["/bank-tx-api"]

# ---- build ----
FROM golang:1.26-alpine AS build
WORKDIR /src
COPY go.mod go.sum ./
RUN go mod download
COPY . .
# CGO-free (modernc sqlite) → static, tiny, portable binary.
RUN CGO_ENABLED=0 go build -ldflags="-s -w" -o /line-bunseki ./cmd/server

# ---- run ----
FROM gcr.io/distroless/static-debian12:nonroot
COPY --from=build /line-bunseki /line-bunseki
EXPOSE 8787
# Bind to all interfaces inside the container; map the port on the host side.
ENTRYPOINT ["/line-bunseki", "-addr", "0.0.0.0:8787", "-db", "/data/line-bunseki.db"]

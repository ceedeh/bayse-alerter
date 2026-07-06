# --- build stage ---
FROM golang:1.25 AS build
WORKDIR /src

# Cache module downloads.
COPY go.mod go.sum ./
RUN go mod download

# Build a static binary (migrations are embedded via //go:embed).
COPY . .
RUN CGO_ENABLED=0 GOOS=linux go build -trimpath -ldflags="-s -w" -o /out/bayse-alerter .

# --- runtime stage ---
FROM gcr.io/distroless/static-debian12:nonroot
WORKDIR /app
COPY --from=build /out/bayse-alerter /app/bayse-alerter
USER nonroot:nonroot
EXPOSE 3000
ENTRYPOINT ["/app/bayse-alerter"]

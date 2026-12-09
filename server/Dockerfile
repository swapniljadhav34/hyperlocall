# HyperLocall API, worker and tools: small, non-root production image (pattern from HyperMedia).
# Stage 1: build static Go binaries.
FROM golang:1.27-alpine AS build
WORKDIR /src
COPY go.mod go.sum ./
RUN go mod download
COPY . .
# CGO off = fully static binaries; -trimpath and -s -w make them smaller and reproducible.
RUN for cmd in api worker admintool seed; do \
      CGO_ENABLED=0 go build -trimpath -ldflags="-s -w" -o /out/$cmd ./cmd/$cmd || exit 1; \
    done

# Stage 2: distroless "static" has no shell or package manager, so there is very little to attack.
FROM gcr.io/distroless/static-debian12:nonroot
COPY --from=build /out/ /app/
USER nonroot:nonroot
EXPOSE 8080
ENTRYPOINT ["/app/api"]

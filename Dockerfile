FROM node:22-bookworm-slim AS dashboard
WORKDIR /src/dashboard
COPY dashboard/package*.json ./
RUN npm ci
COPY dashboard/ ./
RUN npm run build
FROM golang:1.26-bookworm AS build
WORKDIR /src
COPY go.mod go.sum ./
RUN go mod download
COPY . .
COPY --from=dashboard /src/web/dist ./web/dist
RUN CGO_ENABLED=0 go build -trimpath -o /out/cyan-server ./cmd/server && CGO_ENABLED=0 go build -trimpath -o /out/cyan-setup ./cmd/setup
FROM debian:bookworm-slim
RUN apt-get update && apt-get install -y --no-install-recommends ca-certificates && rm -rf /var/lib/apt/lists/* && useradd --uid 10001 --create-home cyan && mkdir -p /home/cyan/data && chown cyan:cyan /home/cyan/data
COPY --from=build /out/ /usr/local/bin/
USER cyan
ENV GB_MODE=external GB_HOST=0.0.0.0 GB_DATA_DIR=/home/cyan/data
EXPOSE 8080
CMD ["cyan-server"]

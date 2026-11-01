FROM node:22.17.1-alpine AS web
WORKDIR /src/apps/web
COPY apps/web/package*.json ./
RUN npm ci
COPY apps/web/ ./
RUN npm run build

FROM golang:1.26.10-alpine AS backend
WORKDIR /src
COPY go.mod go.sum ./
RUN go mod download
COPY cmd ./cmd
COPY internal ./internal
RUN --mount=type=cache,target=/root/.cache/go-build CGO_ENABLED=0 go build -trimpath -ldflags='-s -w' -o /out/cluster-brain ./cmd/api

FROM gcr.io/distroless/static-debian12:nonroot
WORKDIR /app
COPY --from=backend /out/cluster-brain /app/cluster-brain
COPY --from=web /src/apps/web/dist /app/web
COPY LICENSE /app/LICENSE
COPY THIRD_PARTY_LICENSES.txt /app/THIRD_PARTY_LICENSES.txt
ENV CB_LISTEN=0.0.0.0:8080 CB_WEB_DIR=/app/web
USER 65532:65532
EXPOSE 8080
ENTRYPOINT ["/app/cluster-brain"]

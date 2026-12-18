FROM node:24.24.0-trixie-slim AS web
WORKDIR /src/web/_ui
COPY web/_ui/package*.json ./
RUN npm ci --no-audit --no-fund
COPY web/_ui/ ./
RUN npm run build

FROM golang:1.27.5-trixie AS build
WORKDIR /src
ENV CGO_ENABLED=0
COPY go.mod go.sum ./
COPY cmd/ cmd/
COPY internal/ internal/
COPY web/assets.go web/
COPY --from=web /src/web/_ui/dist web/_ui/dist
RUN go test ./...
ARG VERSION=dev
RUN go build -trimpath -ldflags "-s -w -X main.version=${VERSION}" -o /out/bookshelf ./cmd/bookshelf

FROM gcr.io/distroless/static-debian13:nonroot
COPY --from=build /out/bookshelf /bookshelf
ENV BOOKSHELF_LISTEN=0.0.0.0:8080
EXPOSE 8080
ENTRYPOINT ["/bookshelf"]

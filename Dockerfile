FROM --platform=$BUILDPLATFORM node:18.20-alpine AS web-build
WORKDIR /src/web
COPY web/package*.json ./
RUN npm ci
COPY web/ ./
RUN npm run build

FROM --platform=$BUILDPLATFORM golang:1.27.3-alpine AS go-build
ARG GOPROXY=https://goproxy.cn,direct
ENV GOPROXY=${GOPROXY}
WORKDIR /src
COPY go.mod go.sum ./
RUN go mod download
COPY cmd/ cmd/
COPY internal/ internal/
ARG TARGETOS
ARG TARGETARCH
ARG VELIN_VERSION=dev
ARG VELIN_DATABASE=false
RUN build_tags=""; \
    if [ "${VELIN_DATABASE}" = "true" ]; then build_tags="database"; fi; \
    build_args=""; if [ -n "${build_tags}" ]; then build_args="-tags ${build_tags}"; fi; \
    CGO_ENABLED=0 GOOS="${TARGETOS}" GOARCH="${TARGETARCH}" go build -trimpath ${build_args} -ldflags="-s -w -X github.com/ttyob/velin-web-ssh/internal/version.Current=${VELIN_VERSION}" -o /velin ./cmd/velin

FROM alpine:3.22
RUN apk add --no-cache ca-certificates fontconfig font-dejavu font-wqy-zenhei && addgroup -S velin && adduser -S -G velin velin
WORKDIR /app
COPY --from=go-build /velin /app/velin
COPY --from=web-build /src/web/dist /app/web/dist
RUN mkdir /app/data && chown -R velin:velin /app
USER velin
ENV VELIN_ADDR=0.0.0.0:8377 VELIN_DATA_DIR=/app/data VELIN_WEB_DIST=/app/web/dist VELIN_HOST_PORT_ADDR=127.0.0.1 VELIN_GUACD_ADDR=127.0.0.1:4822 VELIN_DESKTOP_PROXY_ADDR=127.0.0.1
VOLUME ["/app/data"]
EXPOSE 8377
ENTRYPOINT ["/app/velin"]

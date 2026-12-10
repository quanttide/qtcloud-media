# qtcloud-media provider 镜像：Go 多阶段构建。
#
# 构建上下文必须是仓库根（与 CLI/studio 同级约定一致）：
#   docker build -f src/provider/Dockerfile .
#
# 本服务不做排版，因此镜像里只有 Go 二进制，没有 Rust 工具链：
# html 由 CLI / studio 本地渲染后提交。
#
# 本地开发不走镜像（file 驱动 + 各 scope 的 data/）；镜像给 FC / 自托管，
# 持久化走 oss 驱动（QTCLOUD_MEDIA_STORE_DRIVER=oss，凭证 QTCLOUD_OSS_*）。

FROM golang:1.26-alpine AS build

WORKDIR /src

ARG GOPROXY=https://goproxy.cn,direct
ENV GOPROXY=${GOPROXY}
ARG VERSION=dev

COPY src/provider/go.mod src/provider/go.sum ./
RUN go mod download

COPY src/provider/ ./
# CGO_ENABLED=0：静态二进制，alpine 里直接跑
RUN CGO_ENABLED=0 go build -trimpath -ldflags="-s -w -X main.version=${VERSION}" \
    -o /out/qtcloud-media-provider ./cmd/qtcloud-media-provider

FROM alpine:3.20

RUN addgroup -S app && adduser -S -G app app
COPY --from=build /out/qtcloud-media-provider /usr/local/bin/qtcloud-media-provider

USER app
# 与默认监听端口一致（QTCLOUD_MEDIA_ADDR 缺省 127.0.0.1:8787，FC 上覆盖为 0.0.0.0:8787）
EXPOSE 8787
# 容器里日志用 json
ENV QTCLOUD_MEDIA_LOG_FORMAT=json

CMD ["/usr/local/bin/qtcloud-media-provider"]

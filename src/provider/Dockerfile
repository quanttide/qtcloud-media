# qtcloud-media provider 镜像：多阶段构建。
#
# 路径依赖 qtcloud-media-cli（../cli），构建上下文必须是仓库根：
#   docker build -f src/provider/Dockerfile .
#
# 本地开发不走镜像（file 驱动 + 各 scope 的 data/）；镜像给 FC / 自托管，
# 持久化走 oss 驱动（QTCLOUD_MEDIA_STORE_DRIVER=oss，凭证 QTCLOUD_OSS_*）。

FROM rust:1.97-alpine AS build

WORKDIR /src
COPY . .
# --locked：Cargo.lock 与清单同锁，依赖变了先改清单再更新锁
RUN cargo build --release --locked --manifest-path src/provider/Cargo.toml

FROM alpine:3.20

RUN addgroup -S app && adduser -S -G app app
COPY --from=build /src/src/provider/target/release/qtcloud-media-provider /usr/local/bin/qtcloud-media-provider

USER app
# 与默认监听端口一致（QTCLOUD_MEDIA_ADDR 缺省 127.0.0.1:8787，FC 上覆盖为 0.0.0.0:8787）
EXPOSE 8787
# 容器里日志用 json
ENV QTCLOUD_MEDIA_LOG_FORMAT=json

CMD ["/usr/local/bin/qtcloud-media-provider"]

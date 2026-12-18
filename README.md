# LitePreview v1

轻量级、低内存、零外部依赖、单 Docker 镜像交付的通用文件在线预览服务（Go 单二进制内嵌 Vue 3 SPA + Gotenberg 9 LibreOffice 按需启停）。

## 核心特性

- **零外部中间件**：进程内 `singleflight` 并发去重 + 信号量限流 + 本地磁盘 LRU/TTL 淘汰缓存。
- **单镜像低内存**：基于 `gotenberg/gotenberg:9-libreoffice` + `fonts-noto-cjk`，默认 `LIBREOFFICE_AUTO_START=false` 且空闲 3 分钟自动回收 LibreOffice 进程。
- **P0 + P1 全格式覆盖（按需懒加载分包）**：
  - **Office / 矢量 / PDF**：`doc/docx/dotx/ppt/pptx/odt/odp/rtf/vsd/vsdx/wmf/emf/eps`（Gotenberg 9 流式转 PDF）、`pdf`（Range 分片直出）。
  - **电子表格双模式**：`xls/xlsx/csv/ods` 默认 `@vue-office/excel` 原生渲染，支持一键切换 Gotenberg `singlePage=true` PDF 视图。
  - **常规与特殊图片**：`jpg/png/gif/webp/bmp/ico`（Viewer.js）、`svg`（沙箱 iframe）、`tif/tiff`（utif2 多页解码）、`psd`（ag-psd + 服务端降级）、`heic/heif`（heic-to）。
  - **代码与 Markdown**：`<= 500KB` 使用 Shiki 秒开，`> 500KB` 切换只读 Monaco Editor，`> 10MB` 仅拉取首尾 Range 片段。
  - **压缩包零落盘虚拟流**：`zip/tar/tar.gz/tgz/rar/7z/jar`（`mholt/archives` 目录树 + 单条目按需抽流复用预览）。
  - **音视频**：`mp4/webm/mp3/wav/ogg/flv/ts/m3u8`（Range 字节流 + Artplayer / hls.js / mpegts.js）。
  - **P1 专业格式**：OFD（`@ofdrw/ofdrw-viewer-ui`）、EML/MSG（`postal-mime` + `msgreader` 沙箱）、EPUB（`foliate-js`）、3D 模型（`online-3d-viewer`）、CAD DXF（`@mlightcad/cad-simple-viewer`，DWG 默认关闭可配）、XMind（`simple-mind-map`）、BPMN（`bpmn-js`）。
- **内建安全防线**：SSRF + DNS Rebinding (`net.Dialer.Control`)、ZipSlip 路径穿越阻断、压缩炸弹限额、可选 `API_SECRET`（`X-API-Key` / HMAC-SHA256）、防篡改 Canvas 动态水印。

## 快速启动

### 1. 构建并运行单 Docker 镜像（1GB 内存限额）

```bash
docker build -f docker/Dockerfile -t lite-preview:v1 .

docker run -d \
  --name lite-preview \
  --memory=1g \
  -p 8080:8080 \
  -v preview-cache:/data/cache \
  lite-preview:v1
```

启动后访问 `http://localhost:8080` 即可拖拽上传预览。

### 2. 本地开发与测试

```bash
# 运行 Go 全部单元与集成测试（含竞态检测）
make test

# 编译前端并生成内嵌单二进制
make build
```

## REST API 概览

- `POST /api/v1/upload`：流式上传文件（`multipart/form-data`，字段 `file`、可选 `watermark`）。
- `GET /onlinePreview?url=<base64_or_url>`：兼容 kkFileView 的远程 URL 预览入口（需 `ENABLE_URL_FETCH=true`；建议配置 `URL_ALLOW_HOSTS` 域名/IP/CIDR 白名单，内网目标可显式加入白名单或开启 `URL_ALLOW_PRIVATE=true`）。
- `GET /api/v1/preview/:id/meta`：获取预览元数据。
- `GET /api/v1/file/:id/raw`：原文件流（完整支持 HTTP `Range`）。
- `GET /api/v1/file/:id/pdf`：Office/Visio/PSD 转换 PDF 流（支持 `singlePage=true`、`password`、`watermark` 及 HTTP `Range`）。
- `GET /api/v1/archive/:id/tree` / `POST /api/v1/archive/:id/extract`：压缩包目录树与单条目零落盘抽取。
- `GET /healthz`：健康检查（校验 Go 与内部 Gotenberg 进程）。

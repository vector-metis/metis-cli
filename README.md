# Metis CLI

Metis 应用开发 CLI，使用 Go 编写，用于初始化应用工作目录、打包 MPK、校验包、上传前预检、安装/升级模拟和检查包元数据。

## 安装

```bash
npm install -g @vector-metis/cli
```

也可以从 GitHub Releases 下载对应平台的原生二进制。npm 包不会在 `postinstall` 阶段临时下载二进制；平台包由同一次 CI 构建生成。

## 命令

```text
metis init [目录]
metis pack <工作目录> --output <文件.mpk>
metis validate <工作目录或文件.mpk>
metis preflight <工作目录或文件.mpk> [--json]
metis simulate install <工作目录或文件.mpk> [选项]
metis simulate upgrade <工作目录或文件.mpk> [选项]
metis inspect <工作目录或文件.mpk>
metis check-mcp <Streamable HTTP URL>
metis check-skill <Skill 目录或 .zip>
metis preview-openapi <OpenAPI YAML 或 JSON> [--json]
```

`preflight` 在上传完整包前复用 MPK 门禁，`--json` 适合 CI。`simulate` 展示架构、节点、模型和共享存储的自动选择；可用
`--node-id`、`--model slot=model`、`--setting key=value` 和 `--shared-bucket` 做高级覆盖。secret 默认值只显示为已设置或脱敏值。

`check-mcp` 只执行 `server/discover` 和 `tools/list`，不会调用工具；`check-skill` 校验独立 Skill 的结构、frontmatter、大小和文件摘要；`preview-openapi` 只在本地解析 OpenAPI 3.0/3.1，不访问上游地址或保存凭据。

## Manifest 挂载与 Overlay

应用运行时由平台为每个安装分配独立的 scope。Manifest 中的沙箱挂载使用 `source + subpath`：`source` 是
`program`、`config`、`data`、`log`、`tmp` 或 `overlay` 之一，`subpath` 是根目录内的规范化相对路径；应用不需要知道 Worker 的宿主路径。

常驻 service 必须在 manifest 中声明生命周期，源 Compose 不得声明 `restart` 或 `x-metis`：

```yaml
services:
  web:
    lifecycle: {restart: unless-stopped}
```

包内的静态文件必须位于 `overlay/` 下，manifest 通过 `source: overlay` 和 `subpath` 挂载。例如：

```yaml
services:
  web:
    mounts:
      - {source: overlay, subpath: config.yaml, target: /etc/app/config.yaml, read_only: true}
      - {source: overlay, subpath: static, target: /usr/share/nginx/html, read_only: true}
```

`source: ./config.yaml`、绝对路径、`..` 路径、可写 overlay 挂载和 `${METIS_DIR_*}` 旧宿主目录占位符都会被
`validate`/`pack` 拒绝。镜像声明的 volume target 也必须有 manifest 挂载绑定。旧包不会自动改写，修改后请重新打包。

## Web 公开路径

平台鉴权是默认和推荐方式，`metis init` 不生成公开路径。公开内容、回调或应用自行管理外部身份的页面可在唯一 HTTP endpoint 上显式声明：

```yaml
endpoints:
  - name: web
    protocol: http
    container_port: 8080
    public_paths: [/public, /callbacks/provider-a]
```

`validate` 和 `pack` 会拒绝相对路径、尾斜杠、点段、转义、重复或互相覆盖的声明；`inspect` 在 manifest 中显示规范排序后的值。`/` 表示整个入口无需平台登录与授权，不应作为省去授权配置的捷径。

## 开发

```bash
go test ./...
go run ./cmd/metis --help
```

## 许可证

Apache-2.0，见 [LICENSE](LICENSE)。

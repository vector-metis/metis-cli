# Changelog

## 0.1.17

- 升级公开契约到 v0.1.14，修复安装计划中新增模型环境变量的解析。
## 0.1.16

- 同步公开契约 `metis-sdk-contracts v0.1.13`，在打包、预检和安装模拟中识别 `stt`、`tts`、`image`、`moderation`、`realtime` 插槽。

## 0.1.15

- 同步公开契约 `metis-sdk-contracts v0.1.11`：manifest 支持应用权限声明 `permissions`（权限点、预置角色、组织目录访问），校验错误返回 `MPK-MANIFEST-PERMISSIONS`。

## 0.1.14

- 同步公开契约 `metis-sdk-contracts v0.1.10`：manifest Web endpoint 支持 `standalone`。

## 0.1.13

- 增加 `check-mcp`，校验 MCP 2026-07-28 Streamable HTTP、发现结果和工具 Schema。
- 增加 `check-skill`，校验独立 Skill 的目录、frontmatter、大小和文件摘要。
- 增加 `preview-openapi`，离线预览 OpenAPI 3.0/3.1 转虚拟 MCP 的工具和风险。
- 同步公开契约 `metis-sdk-contracts v0.1.9`，统一 `manifest.provides`、Skill 门禁和 OpenAPI 解析。

## 0.1.12

- 增加 `preflight`，在上传前执行 manifest 和 MPK 预检。
- 增加 `simulate install` 与 `simulate upgrade`，展示平台自动选择和高级覆盖，并对 secret 脱敏。
- `init` 生成显式的空 `settings` 和 `models` 段。

## 0.1.11

- 同步公开路径契约：`validate`、`pack`、`inspect` 复用统一 `public_paths` 校验；`init` 继续默认使用平台鉴权。
- 同步 `metis-sdk-contracts v0.1.7`：支持 `source + subpath`、manifest lifecycle、overlay 文件/目录挂载、image volume 门禁和 Web 公开路径契约。
- `metis inspect` 输出展开后的 manifest mounts 及镜像 volume 匹配事实。
- `metis init` 生成 manifest lifecycle，源 Compose 不再写入 `restart` 或 `x-metis`。

## 0.1.9

- 更新公开 `metis-sdk-contracts` 至 `v0.1.5`，修复规范化 overlay source 在安装计划中重复添加 `./` 的问题。

## 0.1.8

- 更新公开 `metis-sdk-contracts` 至 `v0.1.4`。
- 校验并打包时拒绝 `${METIS_DIR_*}` 旧宿主目录占位符，并保留 overlay 空目录。

## 0.1.7

- 更新公开 `metis-sdk-contracts` 至 `v0.1.3`，`metis validate` 与 `metis pack` 现在接受规范化的 `./overlay`、`./overlay/...` 挂载，并拒绝旧的 overlay source 与 `METIS_DIR_*` 规则。

## 0.1.6

- `metis init` 生成的常驻 Compose service 默认声明 `restart: unless-stopped`。

## 0.1.5

- 使用带 SemVer 依赖约束的公开契约 `metis-sdk-contracts v0.1.1`。

## 0.1.0

- 首次公开发布。

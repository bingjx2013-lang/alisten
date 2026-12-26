# Alisten

在线音乐共享房间，支持实时同步播放、共享队列、多个音乐平台和管理后台。

本项目基于 [bihua-university/alisten](https://github.com/bihua-university/alisten) 的早期版本重构和扩展。

## 自行部署

推荐容器化部署。

### 使用 Docker

供自己使用或本地验证：

```bash
cp .env.example .env
# 在 .env 中设置后台 token 和部署的版本号
docker compose up -d --wait
```

打开 <http://localhost:9876/admin>，输入刚设置的 `ALISTEN_ADMIN_TOKEN`，然后创建常驻房间并按需登录音乐平台账号。

生产部署：

为应用和对象存储分别准备一个域名，并将其解析到部署服务器。随后在 `.env` 中填写生产环境配置，再执行：

```bash
docker compose \
  -f compose.yaml \
  -f compose.prod.yaml \
  up -d --wait
```

更新：

```bash
vim .env
# 将 ALISTEN_VERSION 修改为目标版本号
# 然后使用原来的部署命令重新启动
```

修改源代码后，自行构建和启动：

```bash
docker compose \
  -f compose.yaml \
  -f compose.local.yaml \
  up -d --build --wait
```

### 使用 Helm

Kubernetes 版本需为 1.30 或更高。该 Chart 仅包含 serve、worker 和 web，数据库、Valkey 和 S3 兼容对象存储需要单独部署。数据库需为 PostgreSQL 18 或更高。

参照 `helm/alisten/values.yaml` 配置域名、依赖服务地址和凭据，再执行：

```bash
# 命令中的 <release-version> 替换为真实的版本号
helm install alisten \
  oci://ghcr.io/dihemoe/alisten/charts/alisten \
  --version <release-version> \
  --namespace alisten \
  --create-namespace \
  -f values.yaml
```

更新：

```bash
# 命令中的 <release-version> 替换为真实的版本号
helm upgrade alisten \
  oci://ghcr.io/dihemoe/alisten/charts/alisten \
  --version <release-version> \
  --namespace alisten \
  -f values.yaml \
  --atomic \
  --wait \
  --timeout 6m
```

serve 和 worker 使用 `Recreate` 策略更新，暂不支持滚动发布。

## 开放 API

常驻房间支持生成 API Key，供第三方应用（如 IM 平台机器人）调用本项目的开放接口。调用时须通过 `Authorization: Bearer <API Key>` 请求头进行身份鉴权。API Key 仅在生成或重置时返回一次，请妥善保管。

完整的接口定义、请求参数与响应结构见 [OpenAPI 规范文件](protocol/openapi.gen.json)。房间事件流不是一问一答的接口，规范文件没有收录。

| 接口 | 说明 |
| --- | --- |
| `GET /api/room/search/tracks` | 搜索曲目 |
| `GET /api/room/search/playlists` | 搜索歌单 |
| `GET /api/room/playlists/{source}/{playlistId}/tracks` | 获取歌单内的曲目 |
| `GET /api/room/recommendations` | 获取推荐曲目 |
| `POST /api/room/queue` | 按曲目或关键词点歌 |
| `DELETE /api/room/queue/{entryId}` | 删除等待队列中的指定曲目 |
| `POST /api/room/queue/{entryId}/likes` | 为等待队列中的指定曲目点赞 |
| `POST /api/room/skip-votes` | 投票跳过当前播放的曲目 |
| `PATCH /api/room/settings` | 设置播放模式 |
| `POST /api/room/messages` | 发送房间聊天消息 |
| `GET /api/room/events` | 订阅房间事件流 |

## 音乐来源

除网易云音乐、QQ 音乐和哔哩哔哩外，本分支还接入酷狗音乐与汽水音乐：

- 酷狗音乐：歌曲/歌单搜索、公开歌单导入、歌曲详情、公开歌词和播放地址；仅接受非付费完整音频，不将试听片段或付费曲目冒充完整歌曲。
- 汽水音乐：支持公开歌曲分享页和分享短链解析、元数据、歌词及可用音频；仅提供试听片段或需要会员权限时会拒绝加入播放。当前汽水音乐公开关键词搜索接口要求官方客户端签名，本项目不伪造签名，因此暂不提供汽水站内关键词搜索，可粘贴汽水歌曲分享链接点歌。

平台内容接口由各音乐平台控制，可能随时变化。适配器不绕过登录校验、付费权限或数字版权保护。

## 使用与版权

本项目不提供音乐平台的内容及其使用授权。音乐平台的名称、音频、封面和歌词等内容的权利归各自权利人所有。

请遵守音乐平台的服务条款和适用法律，仅播放、下载或分享你有权使用的内容。

## 许可证

本项目采用 [MIT](LICENSE) 许可证。

## Windows 桌面版（一键安装）

Windows 10/11 x64 桌面客户端可通过 GitHub Actions 自动构建为单文件安装程序。打开仓库的 [Windows Desktop Installer 工作流](https://github.com/bingjx2013-lang/alisten/actions/workflows/desktop-windows.yml)，选择最新一次成功运行，在 Artifacts 下载 `alisten-windows-x64-installer` 并解压，双击 `Alisten-Setup-0.1.0-Windows-x64.exe` 即可安装。安装程序会创建桌面和开始菜单快捷方式。

首次启动时输入已部署的 Alisten 服务地址（建议 HTTPS），保存后即可进入桌面客户端；之后可使用 `Ctrl + ,` 修改服务器地址。桌面客户端本身不捆绑数据库或服务端，必须先有可访问的 Alisten 服务。当前安装包为 Windows x64，尚未进行代码签名，Windows 可能显示“未知发布者”提示。

## Android 客户端（开发中）

Android 原生客户端位于 `android/`，使用 Kotlin、Jetpack Compose 和 Media3。当前首期功能包含 HTTPS 服务地址配置、游客登录、账号注册/登录、房间列表、创建临时房间、加入房间、酷狗歌曲/歌单搜索、歌单曲目浏览与点歌、房间聊天。房间快照、播放和队列事件经 WebSocket 实时同步，断线自动重连。成员令牌和设备登录凭证使用 AndroidX 加密偏好存储；Media3 MediaSessionService 支持后台播放及系统锁屏/通知栏媒体控制。Android Debug APK 由 GitHub Actions 的 Android 工作流构建并作为 Artifact 提供；该客户端目前仍在开发阶段，尚不替代 Web 管理后台。

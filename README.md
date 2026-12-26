# TopDist

一个轻量、自托管的私人 iOS App 分发平台，面向 Ad Hoc 签名的小团队或个人使用。

核心思路：一个带管理界面的 HTTPS 文件服务 + IPA 元数据解析。Go 单二进制 + SQLite + Vue 3，无需容器编排、消息队列或外部数据库，部署在一台现有 VPS 上即可。

## 功能

- **多 App 管理**：以 `bundle_id` 唯一识别应用，每个应用保留多个历史构建版本
- **IPA 上传与自动解析**：解析二进制 `Info.plist` 与 `embedded.mobileprovision`（CMS/PKCS#7），提取名称、版本号、构建号、最低系统版本、图标、签名类型、团队名、UDID 白名单与描述文件到期时间，并带 zip bomb / 路径穿越防护
- **自动生成 manifest.plist**：由解析结果直接生成 OTA 安装清单，无需手工填写
- **网页一键安装**：提供安装落地页、二维码与 `itms-services` 链接，手机扫码后在 Safari 安装
- **UDID 收集与管理**：下发 Profile Service 描述文件自动采集设备 UDID，回调幂等入库；支持手动补录、备注、导出与清除采集描述文件
- **版本检测与更新提示**：提供公开的版本查询接口，以及可直接拖入 App 的 Swift 更新组件
- **私人访问控制**：管理员会话保护所有管理接口；安装资源使用带过期时间的 HMAC 签名 URL，不依赖 Cookie

## 技术栈

| 层 | 选型 |
|---|---|
| 后端 | Go 1.22+，标准库 `net/http`（Go 1.22 路由模式）、`modernc.org/sqlite`（纯 Go 免 CGO）、`howett.net/plist`、`go.mozilla.org/pkcs7`、`golang.org/x/crypto/bcrypt` |
| 前端 | Vue 3 + Vite + `qrcode`，构建产物通过 `go:embed` 嵌入 Go 二进制 |
| 存储 | SQLite（WAL 模式），单目录 `data/` 存数据库、IPA、图标与签名密钥 |
| iOS | `ios/TopDistUpdate.swift`，无第三方依赖，Swift 6 严格并发兼容（iOS 16+） |

## 目录结构

```
.
├── cmd/server/          # 服务入口
├── internal/
│   ├── config/          # 环境变量与密钥初始化
│   ├── store/           # SQLite schema 与数据访问（apps/builds/devices/users/install_events）
│   ├── ipa/             # IPA 安全解压、Info.plist / mobileprovision 解析、manifest 生成
│   ├── auth/            # 管理员会话、bcrypt、HMAC 签名安装 URL
│   ├── udid/            # .mobileconfig 生成与回调解析
│   └── api/             # HTTP 路由、管理接口、安装接口、落地页
├── web/                 # Vue 3 管理界面（embed.go 嵌入 dist/）
├── ios/                 # TopDistUpdate.swift
├── deploy/              # systemd unit 与 nginx 示例配置
├── Makefile             # build / web / test / dev / clean
└── data/                # 运行时数据（已 gitignore）
```

## 快速开始（本地）

需要 Go 1.22+、Node.js 18+。

```bash
# 关键：web/dist 未入库，首次必须先构建前端，否则 go:embed 会因目录不存在而编译失败
make build

TOPDIST_ADDR=:8080 \
TOPDIST_DATA=./data \
TOPDIST_BASE_URL=http://localhost:8080 \
TOPDIST_ADMIN_PASS=your-password \
./bin/topdist
```

打开 `http://localhost:8080`，使用 `admin` / `TOPDIST_ADMIN_PASS` 登录。未设置 `TOPDIST_ADMIN_PASS` 时，首次启动会在终端随机生成初始密码并打印，可在「设置」中修改。

运行测试：

```bash
make test
```

## 部署到 VPS

1. 使用 GitHub Actions 自动构建或本地编译：
   - **CI**：每次推送或 PR 到 `main` 会自动构建前端、运行测试，并在 Actions 中产出 `topdist-linux-amd64` / `topdist-linux-arm64` Artifacts。
   - **Release**：在 GitHub 仓库 **Actions → Release → Run workflow** 手动输入版本号（如 `v0.1.0`），会自动交叉编译 `linux/amd64`、`linux/arm64`、`darwin/arm64` 并连同 `checksums.txt` 发布到 Releases。
   - **本地编译**：

```bash
make build
mkdir -p /opt/topdist/{bin,data}
cp bin/topdist /opt/topdist/bin/
cp -r deploy/* /etc/  # 按需修改路径与域名
```

2. 配置 `deploy/topdist.service` 中的 `TOPDIST_BASE_URL=https://dist.example.com`、`TOPDIST_DATA` 与 `TOPDIST_ADMIN_PASS`，启动服务：

```bash
systemctl daemon-reload
systemctl enable --now topdist
```

3. 用 nginx + Let's Encrypt 配置 HTTPS，参考 `deploy/nginx.conf.example`（注意 `client_max_body_size 1024m`、`proxy_request_buffering off`）。

**HTTPS 是硬要求**：iOS OTA 安装要求 manifest 与 IPA 全部通过 HTTPS 获取，且证书必须被 iOS 信任（Let's Encrypt 即可，自签证书会导致安装失败）。

### 环境变量

| 变量 | 默认值 | 说明 |
|---|---|---|
| `TOPDIST_ADDR` | `:8080` | 监听地址，nginx 反代时建议 `127.0.0.1:8080` |
| `TOPDIST_DATA` | `./data` | 数据目录，存放 SQLite、IPA、图标和 `secret.key` |
| `TOPDIST_BASE_URL` | `http://localhost:8080` | 对外访问的完整根地址，部署时必须设为公网 HTTPS 域名 |
| `TOPDIST_ADMIN_USER` | `admin` | 管理员用户名 |
| `TOPDIST_ADMIN_PASS` | 随机生成 | 初始管理员密码；首次启动后可在界面修改 |
| `TOPDIST_UPLOAD_TOKEN` | 空 | 可选，用于 CI/CD 通过 `Authorization: Bearer <token>` 调用 `POST /api/apps` 上传 IPA（也可在「设置」中生成） |
| `TOPDIST_RETAIN_BUILDS` | `0` | 可选，每个应用自动保留最近 N 个构建，`0` 表示不限制（也可在「设置」中调整） |
| `secret.key` | 自动生成 | 位于 `TOPDIST_DATA` 下，用于会话与安装链接签名，务必备份、勿泄露 |

签名链接与会话有效期：安装链接 30 分钟（`InstallTTL = 1800`），登录会话 24 小时（`SessionTTL = 86400`）；当 `TOPDIST_BASE_URL` 以 `https://` 开头时自动启用 Secure Cookie。

## 使用流程

1. **收集 UDID**：在「设备」页获取采集描述文件链接，用 iPhone Safari 打开并安装；设备回调后 UDID 自动入库。采集完成后可下载清除描述文件，避免「设置」中留下残留配置。
2. **注册设备**：复制 UDID 列表，到 Apple Developer Portal 注册设备，更新 Ad Hoc Provisioning Profile 并重新打包 IPA。
3. **上传 IPA**：在「应用」页拖拽上传，系统自动解析信息并展示该包覆盖多少台已登记设备、描述文件何时到期。
4. **安装**：点击「安装」获取二维码或落地页链接，用 iPhone Safari 打开并点击安装。首次安装 Ad Hoc 包需到「设置 → 通用 → VPN 与设备管理」信任开发者证书。
5. **App 内更新**：在「应用 → 版本」弹窗中复制自动生成的 Swift 初始化代码，把 `ios/TopDistUpdate.swift` 拖入 App Target。

## App 内版本检测

将 `ios/TopDistUpdate.swift` 加入 App Target，在 `applicationDidBecomeActive` 或首页 `viewDidAppear` 中调用：

```swift
TopDistUpdate.configure(
    TopDistUpdate.Configuration(
        baseURL: "https://dist.example.com",
        installToken: "<在平台 应用 > 版本 > App 内更新令牌 中复制>"
    ),
    strings: TopDistUpdateStrings(
        title: "有新版本",
        laterButton: "稍后",
        updateButton: "立即更新"
    )
)
Task { @MainActor in try? await TopDistUpdate.checkAndPrompt() }
```

`checkAndPrompt()` 会请求 `/api/check-update`，发现新版本时弹出更新提示；用户点击更新后，才凭安装令牌调用 `/api/app-install` 换取 30 分钟有效的签名 `itms-services` 链接并跳转安装。管理界面可随时停用或轮换令牌；轮换后已发布 App 内的旧令牌会失效，需重新打包发布。

## API 概览

需要管理员会话的接口（HttpOnly Cookie）：

| 方法 | 路径 | 说明 |
|---|---|---|
| `POST` | `/api/login`、`/api/logout` | 登录 / 退出（含频率限制） |
| `GET` | `/api/me`、`POST /api/auth/password` | 当前用户 / 修改密码 |
| `GET/POST` | `/api/apps` | 应用列表 / 上传 IPA（`POST` 也支持 `Authorization: Bearer <upload_token>`） |
| `GET/DELETE` | `/api/apps/{id}` | 应用详情 / 删除应用及其构建 |
| `POST` | `/api/apps/{id}/prune` | 清理旧构建，仅保留最近 `keep` 个 |
| `GET` | `/api/apps/{id}/builds` | 构建历史（含安装次数） |
| `GET/POST/PATCH` | `/api/apps/{id}/install-token*` | 查看 / 轮换 / 启停安装令牌 |
| `GET/PATCH` | `/api/settings` | 读取 / 更新构建留存策略 |
| `POST/DELETE` | `/api/settings/upload-token*` | 生成/轮换/清除 CI/CD 上传令牌 |
| `GET` | `/api/builds/{id}/install-link` | 签发安装链接与二维码落地页 |
| `PATCH/DELETE` | `/api/builds/{id}` | 更新 changelog / 删除构建 |
| `GET/POST` | `/api/devices` | UDID 列表 / 手动补录 |
| `PATCH/DELETE` | `/api/devices/{id}` | 修改备注 / 删除设备 |
| `GET` | `/api/udid/share-link` | 生成免登录临时 UDID 采集链接与二维码 |
| `GET` | `/api/udid/profile.mobileconfig` | 下发 UDID 采集描述文件 |
| `GET` | `/api/udid/remove.mobileconfig` | 下发清除采集配置 |

公开接口：

| 方法 | 路径 | 说明 |
|---|---|---|
| `GET` | `/api/health` | 健康检查 |
| `POST` | `/api/udid/callback` | 接收设备 UDID 回调 |
| `GET` | `/u/{exp}/{sig}` | 临时签名 UDID 采集页（免登录） |
| `GET` | `/u/{exp}/{sig}/profile.mobileconfig` | 临时签名 UDID 采集描述文件 |
| `GET` | `/u/{exp}/{sig}/remove.mobileconfig` | 临时签名清除采集描述文件 |
| `GET` | `/api/check-update?bundle_id=&version=&build=` | 版本检测（支持同版本比较 Build 号，不返回 IPA 直链） |
| `GET` | `/api/app-install?bundle_id=&token=` | 凭安装令牌换取签名安装链接 |
| `GET` | `/d/{buildID}/{exp}/{sig}/{name}` | 验签后提供 `manifest.plist` / `app.ipa` / `icon.png` |
| `GET` | `/install/{buildID}/{exp}/{sig}` | 签名安装落地页 |

## 安全设计

- **安装鉴权不依赖 Cookie**：点击 `itms-services` 后由 iOS 系统下载器拉取 manifest 与 IPA，不继承 Safari 登录态。因此管理页登录后才签发绑定构建、资源名与过期时间的 HMAC 签名 URL，篡改或过期返回 403。
- **公开接口不泄露安装包**：`/api/check-update` 只返回版本与更新说明；IPA 地址仅在通过安装令牌或管理员会话换取后出现。
- **不可信 IPA 防护**：上传限 1 GiB，解压限制文件数与总大小，拒绝路径穿越条目。
- **登录保护**：密码 bcrypt 哈希，按 IP 限制登录尝试频率，会话 Cookie 为 HttpOnly（HTTPS 下加 Secure）。

## 已知限制

- 仅支持 Ad Hoc / Development 签名的 IPA，App Store 包无法这样分发。
- Ad Hoc 每个开发者账号每年最多注册 100 台设备，Provisioning Profile 一年过期，需定期在 Apple Developer Portal 维护并重新签名。
- Apple 没有公开的设备注册 API，IPA 重签依赖 macOS 的 `codesign` / `security`，因此「采集 UDID → 自动注册 → 重签」无法在 Linux VPS 上闭环；本平台负责采集、校验与导出，注册与重签需在 Mac 上完成。
- iOS 不开放已安装 App 列表，网页端无法自动检测用户手机上的版本；真正的更新提示需由 App 集成 `TopDistUpdate.swift`。

## License

采用自定义的「署名与非商业授权」许可：允许免费使用、修改和分发（须保留 `Copyright (c) 2026 cnliucheng` 与许可文本，并注明修改），商业使用须事先取得作者书面授权。详见 [LICENSE](LICENSE)。

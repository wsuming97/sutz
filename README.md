# 服务器监控面板

[![GitHub Release](https://img.shields.io/github/v/release/wsuming97/sutz?style=flat-square)](https://github.com/wsuming97/sutz/releases)
[![License](https://img.shields.io/github/license/wsuming97/sutz?style=flat-square)](LICENSE)

基于 [Komari](https://github.com/komari-monitor/komari)（Go 后端）+ [Komari-Next](https://github.com/tonyliuzj/komari-next)（Next.js 前端主题）二次开发的服务器监控面板。

## 功能特性

- 📊 实时服务器状态仪表盘（CPU、内存、磁盘、网络流量）
- 📈 历史负载与延迟图表（平滑曲线）
- 🔍 TCP / ICMP / HTTP 多协议延迟监测
- 💰 计费管理（到期时间 / 价格 / 货币 / 计费周期 / 自动续费）
- ✨ 独立可选主题 `lumina-plus-clean`（基于 LuminaPlus v1.3.8 二次开发：干净静态背景无雨滴动效、桌面四列紧凑卡、今日流量弹窗、真实探针适配与凭据剥离，保留原后台/终端及 `default` 主题回退）
- 🔔 离线/负载/流量告警通知（Telegram / Bark / 邮件 / Webhook）
- 🔐 登录认证（含 2FA 双因素认证）
- 🔑 OAuth 第三方登录（GitHub / OIDC / QQ / Cloudflare）
- 💻 一键部署 Agent 命令生成（支持 Linux / Windows / macOS）
- 🎨 6 种配色主题 + 5 种卡片布局 + 4 种图表样式
- 🌓 深色/浅色模式
- 🌐 多语言（English / 简体中文 / 日本語）
- 📱 响应式设计，适配桌面和移动设备

## 技术栈

| 组件 | 技术 |
|------|------|
| **前端框架** | Next.js 16 (App Router, 静态导出) / 可选主题 `lumina/`：Vite 8 + React 19 |
| **语言** | TypeScript + React 19 / Go 1.26+（CI/Docker 锁定 `1.26.12`） |
| **UI 组件** | shadcn/ui + Radix UI |
| **样式** | Tailwind CSS v4 |
| **图表** | Recharts（默认主题）/ uPlot（`lumina/` 可选主题） |
| **国际化** | react-i18next |
| **后端框架** | Gin + GORM + SQLite |
| **通信协议** | WebSocket + HTTP REST + JSON-RPC2 |
| **容器化** | Docker 三阶段构建 |

## 快速部署

### Docker 一键部署（推荐）

```bash
git clone https://github.com/wsuming97/sutz.git && cd sutz && docker compose up -d
```

启动后访问 `http://你的服务器IP:25774`，**首次访问会自动显示初始化设置页面**，在浏览器中设置管理员账号和密码即可。

## 一键更新

### Docker 镜像一键更新（推荐）

仓库已通过 GitHub Actions 自动构建并推送多架构镜像至 `ghcr.io/wsuming97/sutz:latest`（**已自动编译并预置 `lumina-plus-clean` 可选主题**）。在服务器项目目录执行一条命令即可完成更新，持久化卷 `./data`（含数据库与主题设置）会完整保留，且启动时自动同步最新内置主题文件（不覆盖当前启用主题）：

```bash
cd /path/to/sutz && docker compose pull && docker compose up -d
```

更新后登录 `/admin` → **主题管理** 即可直接点击 **「启用」** `lumina-plus-clean` 和 **「打开主题设置」**，无需再手动上传 ZIP。

### 源码构建更新

如果 `docker-compose.yml` 中使用 `build: .` 从源码构建：

```bash
cd /path/to/sutz && git pull && docker compose up -d --build
```

> ℹ️ `install-komari.sh` 默认指向原上游 `komari-monitor/komari` 二进制发布源，本仓库推荐通过 Docker 镜像方式部署和更新。

## LuminaPlus-Clean 独立主题（可选）

仓库内 `lumina/` 基于 [shanyang242/Komari-Theme-LuminaPlus](https://github.com/shanyang242/Komari-Theme-LuminaPlus) `v1.3.8` 二次开发，使用独立 `short = lumina-plus-clean`（保留 MIT 许可与原作者署名），**不覆盖**原 `defaultTheme`、`/admin` 与 `/terminal`：

- 干净浅色静态背景（支持暗色模式切换），彻底移除雨滴与环境动效，兼容旧缓存/旧服务端配置不自动下雨
- 桌面端约 1500px 宽四列紧凑卡片，移动端单列无横向溢出，支持今日流量悬停/触屏弹窗
- 完整适配真实探针接口（`/api/public`、`/api/nodes`、`/api/rpc2`、`/api/records/*`），缺失插件/Ping 任务优雅降级且不造假，管理员态自动剥离节点 `token`

### 构建与校验主题包

```bash
cd lumina && npm ci --ignore-scripts && npm run package && npm run verify:zip
```

产物为 `lumina/Komari-Theme-LuminaPlus-Clean-v1.3.8.zip`（根目录含 `komari-theme.json`、`preview.png`、`LICENSE`、`dist/index.html` 及完整静态资源）。

### 安装启用与回退

- **Docker 部署（推荐，免上传）**：镜像构建时已自动编译 `lumina/` 并通过 `docker-entrypoint.sh` 在启动时同步至 `./data/theme/lumina-plus-clean`（不修改当前启用主题与已有配置）。直接登录 `/admin` → **主题管理**：
  1. 在 `lumina-plus-clean` 卡片点击 **「启用」**；
  2. 启用后直接点击 **「打开主题设置」**（或访问 `/?view=theme-manage`）配置三网延迟线路与显示项；
  3. 需要回退时点击 **「切回默认」** 即可无损恢复 `default` 主题。
- **手动上传 ZIP（可选）**：如需单独安装自定义版本，同样支持在 `/admin` → **主题管理** 点击 **「上传主题 ZIP」** 上传 `Komari-Theme-LuminaPlus-Clean-v1.3.8.zip`（或携带管理员会话 Cookie 调用 `PUT /api/admin/theme/upload`）。

### 管理员账号说明

| 方式 | 说明 |
|------|------|
| **Web 端初始化（推荐）** | 首次访问面板时自动显示设置页面，在浏览器中输入用户名和密码 |
| 环境变量 | 在 `docker-compose.yml` 中设置 `ADMIN_USERNAME` + `ADMIN_PASSWORD` |

> ⚠️ 管理员账号仅在数据库中无用户时创建（首次启动），后续修改环境变量不会覆盖已有账号。

### Agent 安装

在管理后台添加节点后，系统会生成一键安装命令。在被监控的服务器上执行即可：

```bash
# Linux（示例，实际命令从管理后台复制）
curl -fsSL http://你的面板地址:25774/install.sh | bash -s -- --token YOUR_TOKEN
```

支持 Linux / Windows / macOS，支持 systemd / OpenRC 等多种 init 系统。

### 环境变量

| 变量 | 默认值 | 说明 |
|------|--------|------|
| `ADMIN_USERNAME` | `admin` | 初始管理员用户名 |
| `ADMIN_PASSWORD` | （随机） | 初始管理员密码 |
| `KOMARI_LISTEN` | `0.0.0.0:25774` | 监听地址 |
| `KOMARI_DB_TYPE` | `sqlite` | 数据库类型 |
| `KOMARI_DB_FILE` | `/app/data/monitor.db` | SQLite 路径 |
| `GIN_MODE` | `release` | Gin 运行模式 |
| `KOMARI_CLOUDFLARED_TOKEN` | （空） | Cloudflare Tunnel Token |

### 反向代理（可选）

使用 Nginx 反向代理并启用 HTTPS：

```nginx
server {
    listen 443 ssl http2;
    server_name monitor.example.com;

    ssl_certificate     /path/to/cert.pem;
    ssl_certificate_key /path/to/key.pem;

    location / {
        proxy_pass http://127.0.0.1:25774;
        proxy_set_header Host $host;
        proxy_set_header X-Real-IP $remote_addr;
        proxy_set_header X-Forwarded-For $proxy_add_x_forwarded_for;
        proxy_set_header X-Forwarded-Proto $scheme;

        # WebSocket 支持
        proxy_http_version 1.1;
        proxy_set_header Upgrade $http_upgrade;
        proxy_set_header Connection "upgrade";
    }
}
```

## 卸载 / 删除

### 删除主控（服务端）

在项目目录（`docker-compose.yml` 所在目录）执行：

```bash
cd /path/to/sutz; docker compose down; rm -rf ./data; docker rmi $(docker images -q *server-monitor* 2>/dev/null) 2>/dev/null; echo "主控已清除"
```

### 删除被控机（Agent）

**Linux 一键卸载：**

```bash
systemctl stop komari-agent 2>/dev/null; systemctl disable komari-agent 2>/dev/null; rm -f /etc/systemd/system/komari-agent.service; systemctl daemon-reload; rm -rf /opt/komari; echo "Agent 已清除"
```

**Windows 一键卸载（管理员 PowerShell）：**

```powershell
sc stop komari-agent; sc delete komari-agent; Remove-Item -Recurse -Force "C:\Program Files\komari"; Write-Output "Agent 已清除"
```

> 💡 卸载 Agent 后，记得在管理后台删除对应节点（节点列表 → 操作 → 删除）。

## 项目结构

```
server-monitor/
├── frontend/              # 前端（Next.js）
│   ├── src/
│   │   ├── app/           # Next.js App Router 页面
│   │   ├── components/    # UI 组件
│   │   ├── contexts/      # 状态管理
│   │   ├── hooks/         # 自定义 Hook
│   │   ├── i18n/          # 多语言资源
│   │   ├── utils/         # 工具函数（日期、复制、单位格式化）
│   │   └── global.css     # 全局样式（含 6 套主题变量）
│   ├── komari-theme.json  # 主题配置
│   └── package.json
│
├── lumina/                # 独立可选主题（lumina-plus-clean，Vite 8 + React 19 + uPlot）
│   ├── src/               # 主题源码与 Vitest 单元测试
│   ├── scripts/           # 确定性 ZIP 打包、预览图与校验脚本
│   ├── komari-theme.json  # 独立主题清单（short: lumina-plus-clean）
│   ├── LICENSE            # MIT 许可与原作者署名
│   └── package.json
├── .github/workflows/     # CI 门禁与 GHCR 多架构镜像发布流水线
├── install-komari.sh      # 上游 Komari 安装脚本（默认源：komari-monitor/komari）
├── cmd/                   # 后端启动入口
├── web/                   # HTTP 路由、WebSocket、RPC、静态资源
│   └── rpc/jsonrpc/       # JSON-RPC2 方法（admin/common 命名空间）
├── database/              # 数据模型与存储
│   ├── clients/           # 节点管理（SaveClient / SaveClientInfo）
│   └── models/            # ORM 模型（含 LocalTime 自定义类型）
├── protocol/              # Agent 通信协议 (Protobuf v1/v2)
├── utils/                 # GeoIP、通知、Cloudflare Tunnel
├── Dockerfile             # 多阶段构建（默认前端 + lumina-plus-clean + 后端 + 非特权运行时）
├── docker-entrypoint.sh   # 容器启动脚本（自动同步内置主题到 /app/data/theme）
└── docker-compose.yml     # 一键部署
```

## 本地开发

### 前提条件

- **Node.js** 22+
- **Go** 1.26+（CI/Docker 锁定 `1.26.12`，SQLite 单测/构建需要 CGO 和 GCC）

### 1. 启动后端

```bash
# 编译并运行
CGO_ENABLED=1 go build -o monitor-server .
./monitor-server server
```

### 2. 启动前端开发服务器

```bash
cd frontend

# 配置 API 代理目标
echo "NEXT_PUBLIC_API_TARGET=http://127.0.0.1:25774" > .env.local

# 安装依赖并启动
npm install
npm run dev
```

前端开发服务器默认运行在 `http://localhost:3000`，API 请求会自动代理到后端。

### 3. 开发与校验 `lumina/` 独立主题

```bash
cd lumina
npm ci --ignore-scripts
npm run typecheck
npm test
npm run package
npm run verify:zip
```

## API 端点概览

| 路径 | 方法 | 说明 |
|------|------|------|
| `/api/login` | POST | 用户登录 |
| `/api/logout` | GET | 注销 |
| `/api/clients` | GET (WS) | WebSocket 实时节点列表 |
| `/api/nodes` | GET | 获取节点信息 |
| `/api/recent/:uuid` | GET | 获取节点最近记录 |
| `/api/clients/register` | POST | Agent 注册 |
| `/api/clients/report` | GET/POST | Agent 数据上报 |
| `/api/admin/client/*` | * | 节点管理（增删改查排序） |
| `/api/admin/settings/*` | * | 系统设置 |
| `/api/admin/theme/*` | * | 主题管理 |
| `/api/admin/ping/*` | * | Ping/TCP/HTTP 延迟任务管理 |
| `/api/rpc2` | GET/POST | JSON-RPC2 直连入口 |

## 更新日志

### 未发布 / 最新变更（2026-12）

**`lumina-plus-clean` 独立主题**
- 新增 `lumina/`（基于 `Komari-Theme-LuminaPlus` v1.3.8 二次开发，独立 `short = lumina-plus-clean`，保留 MIT 许可与原作者署名）
- 彻底移除雨滴与全部环境动效，保持干净静态背景并尊重暗色模式；旧缓存/旧 `theme_settings` 含雨滴配置也不再触发渲染
- 桌面默认紧凑四列卡片、移动端单列，保留四项总览、评级、分组/地区筛选、排序、分段资源条、账单到期、TCP/UDP、流量重置、多线路延迟丢包、今日流量悬停/触屏弹窗与详情页图表
- 核对并适配后端 `/api/public`、`/api/nodes`、`/api/rpc2`、`/api/records/*` 与主题设置接口；管理员态剥离节点 `token`，缺失插件或 Ping 任务优雅降级且禁止伪造指标
- 新增可重复确定性 ZIP 构建与校验链路（`npm run package` / `npm run verify:zip`），并在本地隔离实例完成上传、启用、`/admin` 与 `/terminal` 隔离验证及 `default` 回退验证

**工程安全与镜像加固（PR #1 `fix/audit-hardening`）**
- 升级 Go 至 `1.26`（CI 锁定 `1.26.12`）并修复 `govulncheck` 依赖告警
- 移除 `unsafe eval`、旧 `NodeMapView` 与旧 PWA 提示，加固 2FA / RPC2 / Backup 恢复流程与前端核心单测
- 切换为非特权最小 Alpine Docker 运行时镜像，补齐 `.dockerignore`、CI 门禁与 GHCR 多架构发布流水线

### v1.0.0（2026-07-22）

**功能**
- 服务器资源实时监控（CPU / RAM / Disk / 网络）
- 多节点管理与 WebSocket 实时推送
- TCP / ICMP / HTTP 延迟监测与平滑曲线图表
- 计费管理（到期时间 / 价格 / 货币 / 自动续费）
- 管理后台（节点管理 / 操作日志 / Ping 任务 / 系统设置）
- Docker 三阶段构建一键部署
- 用户自定义管理员账号密码
- 多语言支持（中 / 英 / 日）

**修复**
- 到期时间保存后显示"长期"的问题
- 手动输入到期日期无法保存
- 延迟图表曲线平滑化（linear → monotone）
- 仪表盘网络速率显示精度不足
- 日期解析 NaN / 复制功能 HTTP 兼容性
- 分页逻辑与国际化完善

## 致谢

- 后端基于 [komari-monitor/komari](https://github.com/komari-monitor/komari)，MIT 许可证
- 前端主题基于 [tonyliuzj/komari-next](https://github.com/tonyliuzj/komari-next)，MIT 许可证
- 可选独立主题 `lumina/` 基于 [shanyang242/Komari-Theme-LuminaPlus](https://github.com/shanyang242/Komari-Theme-LuminaPlus)，MIT 许可证

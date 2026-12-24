# 智慧社区 · 智享生活

智慧社区（zhihuishequ）是一个面向居民、物业、商户和管理员的课程设计项目。居民可以提交报修、登记访客、缴纳物业费和下单购物。物业人员可以在三维楼宇视图中查看设备读数，从告警定位到楼层，再跟进处理进度。

前端使用 Vue 3、Vite、Pinia、Element Plus、Three.js 和 ECharts，后端使用 Go、Gin、GORM、MySQL 和 Redis。基础服务可独立运行，设备接入、对象存储、短信与 AI 分别配置。

## 功能与入口

| 模块 | 主要功能 | 入口 |
| --- | --- | --- |
| 居民服务 | 注册登录、公告、报修、访客、车位与物业费 | [首页](http://localhost:5173/) |
| 商城 | 商品、门店、购物车、订单、余额与积分抵扣 | 首页的「商城」 |
| 管理后台 | 用户与角色、商品订单、社区事务、AI 报表 | [管理后台](http://localhost:5173/admin) |
| 物联网管理 | 设备筛选、列表与趋势图切换、告警流转 | [检测总览](http://localhost:5173/admin/iot) |
| 数据大屏 | 9 栋楼、12 个默认点位、设备趋势、告警与点位轮播 | [数据大屏](http://localhost:5173/data) |

上述链接指向本地开发服务器。管理页面按角色授权，物联网管理和大屏向管理员及物业人员开放。

## 快速启动

以下命令使用 PowerShell。准备 Go 1.24.5 或更高版本、Node.js 20、npm 10、MySQL 8 和 Redis。两个终端都从仓库根目录打开。

### 1. 创建数据库

先启动 MySQL 和 Redis。用有建库权限的账号在 MySQL 中执行以下语句。

```sql
CREATE DATABASE smart_community CHARACTER SET utf8mb4;
```

为应用单独创建数据库账号，并只授予它在 `smart_community` 库内建表、修改表结构、管理索引和读写数据的权限。首次启动时 GORM 自动创建业务表。新库无需导入 [历史迁移脚本](smartcomunity/sql/)，仓库也没有预置用户、商品或交易数据。

### 2. 启动 Go 后端

在第一个终端执行以下命令。首次运行时复制模板，已有配置可跳过复制步骤。

```powershell
Set-Location .\smartcomunity
Copy-Item .\config\dev.example.yaml .\config\dev.yaml
go mod download
```

在同一终端设置运行参数。按提示输入完整的 MySQL 连接串，格式为 `用户名:密码@tcp(127.0.0.1:3306)/smart_community?charset=utf8mb4&parseTime=True&loc=Local`。请换成自己的数据库账号和密码。

```powershell
$env:APP_ENV = 'dev'
$env:COMMUNITY_DB_DSN = [Net.NetworkCredential]::new('', (Read-Host 'MySQL DSN' -AsSecureString)).Password
$env:COMMUNITY_JWT_SECRET = node -e "process.stdout.write(require('node:crypto').randomBytes(32).toString('hex'))"
$env:COMMUNITY_LOCAL_ONLY = '1'
go run ./cmd
```

默认监听 `127.0.0.1:8080`，Redis 默认连接 `127.0.0.1:6379`。如需更改 Redis 地址或使用密码，请先设置 `COMMUNITY_REDIS_ADDR` 和 `COMMUNITY_REDIS_PASSWORD`。开发命令会生成临时签名密钥，每次更换密钥后需要重新登录。正式部署应通过密钥管理服务注入稳定的随机密钥。

### 3. 启动 Vue 前端

在第二个终端执行以下命令。

```powershell
Set-Location .\frontend
npm ci
npm run dev
```

访问 [注册页](http://localhost:5173/register)，填写唯一登录账号、姓名和密码注册。个人中心支持验证后绑定手机号和邮箱。密码登录无需短信服务。Vite 将 `/api` 请求转发到 `http://127.0.0.1:8080`。后端端口变化时，在启动 Vite 前设置 `COMMUNITY_API_TARGET`。如果 5173 已被占用，请使用 Vite 输出的实际地址。

可在另一个终端运行 `Invoke-RestMethod http://localhost:5173/api/v1/notices` 检查代理和接口。新库中公告列表为空属于正常情况。

### 4. 初始化首个管理员

在自己管理的新数据库中查找刚注册的账号，核对 ID 后再授予管理员权限。以下脚本中的 `NULL` 是保护性占位符，执行前将其替换为该账号的数字 ID。

```sql
USE smart_community;
SELECT id, username, role FROM sys_user;
SET @admin_id = NULL;
UPDATE sys_user SET role = 'admin' WHERE id = @admin_id AND role = 'user';
SELECT id, username, role FROM sys_user WHERE id = @admin_id;
```

退出并重新登录，使新角色写入登录令牌，然后进入 [管理后台](http://localhost:5173/admin)。后续账号可在用户管理中分配角色。

## 物联网与模拟设备

仅查看离线模拟时，启动前端后打开 [离线设备模拟器](http://localhost:5173/iot-local.html)。模拟记录保存在当前浏览器中，不会发送到后台。

要在大屏查看实时读数，需要一个 MQTT Broker。默认台账包含 8 台温湿度设备和 4 台水电表，覆盖 1 至 9 号楼。可在 [设备定义](smartcomunity/internal/iot/devices.go) 查看点位分布。

1. 在 `smartcomunity` 目录执行 `Copy-Item .\config\mqtt.example.yaml .\config\mqtt.local.yaml`。
2. 填写 Broker 地址、用户名、密码和主题前缀。TLS 连接使用 `ssl://主机:端口`。使用私有 CA 时填写 `ca_file`，系统已信任的证书可将该项留空。
3. 重启后端。在另一个终端进入 `smartcomunity` 并执行 `go run ./cmd/mqtt-sender`。
4. 访问 [本地发送器](http://127.0.0.1:9086/)，发送读数后在检测总览中核对设备编号、时间和数值。

发送器和接收端需使用同一 Broker 和主题前缀。也可设置 `MQTT_BROKER`、`MQTT_USERNAME`、`MQTT_PASSWORD`、`MQTT_PREFIX`、`MQTT_CA_FILE` 和 `MQTT_CLIENT_ID`。未设置 Broker 时后端跳过 MQTT 初始化，其他业务仍可运行。

服务器可运行 [演示 Compose](deploy/xiatiao/iot-demo.compose.yaml)。Broker 仅在 `xiatiao_default` 网络接受连接，模拟器每 5 分钟上报默认台账的 12 个点位。后端通过 `COMMUNITY_IOT_DEMO_DSN` 连接独立的 MySQL 演示库，通过 `COMMUNITY_IOT_DEMO_BROKER`、`COMMUNITY_IOT_DEMO_USERNAME` 和 `COMMUNITY_IOT_DEMO_PASSWORD` 接收读数。演示告警不会生成正式报修工单。

部署时把 [Broker 配置](deploy/xiatiao/iot-demo.mosquitto.conf) 和 [ACL](deploy/xiatiao/iot-demo.acl) 分别安装为 `mosquitto.conf` 和 `acl`，并为 Broker 和模拟器配置 `passwords` 与 `simulator.env`。模拟器沿用 `MQTT_` 前缀的配置和 `xiatiao/demo` 主题。将包含 `mqtt-sender` 的后端镜像标记为 `xiatiao-iot-simulator:current` 后启动服务。

## 配置与部署

后端按 `APP_ENV` 读取工作目录中的 `config/<环境名>.yaml`，默认环境是 `dev`。从 [开发模板](smartcomunity/config/dev.example.yaml) 或 [生产模板](smartcomunity/config/prod.example.yaml) 创建本地配置。环境变量可覆盖对应的模板值。

| 用途 | 配置项 | 说明 |
| --- | --- | --- |
| 数据库与认证 | `COMMUNITY_DB_DSN`、`COMMUNITY_JWT_SECRET` | 连接串也可在本地 `db.dsn` 设置。签名密钥只从环境变量读取，长度至少 32 字节 |
| HTTP | `COMMUNITY_SERVER_HOST`、`COMMUNITY_SERVER_PORT` | 覆盖后端监听地址和端口 |
| 文件上传 | `COMMUNITY_MINIO_ENDPOINT`、`COMMUNITY_MINIO_BUCKET`、`COMMUNITY_MINIO_ACCESS_KEY`、`COMMUNITY_MINIO_SECRET_KEY`、`COMMUNITY_MINIO_USE_SSL` | 默认跳过存储桶检查。启用上传前准备好存储桶与访问权限 |
| AI 服务 | `COMMUNITY_AI_API_KEY`、`COMMUNITY_AI_BASE_URL`、`COMMUNITY_AI_MODEL`、`COMMUNITY_AI_REPORT_MODEL`、`COMMUNITY_AI_VISION_MODEL` | 共用 Key 和接口地址。模型分别用于智能管家、报表和垃圾图像识别。未设置报表或视觉模型时沿用智能管家的模型 |
| 人脸核验 | `ALIYUN_ACCESS_KEY_ID`、`ALIYUN_ACCESS_KEY_SECRET`、`ALIYUN_FACEBODY_ENDPOINT` | 需要相应服务授权和可用的图像存储 |
| 短信 | `COMMUNITY_SMS_URL`、可选 `COMMUNITY_SMS_TOKEN` | 支持短信登录、手机号绑定及密码重置。可沿用 Spug 短信模板的调用地址 |
| 邮件 | `COMMUNITY_SMTP_HOST`、`COMMUNITY_SMTP_PORT`、`COMMUNITY_SMTP_USERNAME`、`COMMUNITY_SMTP_PASSWORD`、`COMMUNITY_SMTP_FROM_ADDRESS`、可选 `COMMUNITY_SMTP_FROM_NAME` | 支持邮箱验证码绑定。在 465 端口使用隐式 TLS，其他端口需支持 STARTTLS。也可通过 `COMMUNITY_EMAIL_URL` 和可选 `COMMUNITY_EMAIL_TOKEN` 配置 HTTP 邮件网关 |
| App 下载 | `VITE_APP_DOWNLOAD_URL` | 前端构建时设置，仅填写公开下载地址 |

智能管家和垃圾识别使用支持思考开关的模型时，可设置 `COMMUNITY_AI_ENABLE_THINKING=false`。报表沿用所选模型的思考模式。`COMMUNITY_LOCAL_ONLY=1` 关闭每日自动报表任务。

短信和邮件发送服务需能从后端容器访问。通用 HTTP 网关接收 POST JSON，字段 `targets` 为单个手机号或邮箱，`code` 为六位字符串，`purpose` 为 `login`、`bind` 或 `reset`。设置网关 Token 时，后端通过 `Authorization: Bearer <token>` 发送。网关受理后返回 HTTP 200。Spug 根据模板接口使用 `targets` 或 `to`，并校验响应中的业务状态。验证码有效期为 5 分钟，只能使用一次。

旧账号升级后可以用原手机号和原密码登录，也可以用个人中心显示的登录账号。旧手机号和邮箱需重新验证后才算绑定。用尚未绑定的手机号完成短信登录时，系统会创建一个新账号。

配置 SMTP 后，已绑定邮箱的用户会在订单付款或物业费缴清后收到邮件。商城回执包含商品明细，物业费回执包含账单月份，两者均列出余额支付和积分抵扣。支付与待发回执一同提交，邮件在后台发送并在临时失败后重试。

前端 Docker 镜像内的 Nginx 监听 81 端口，代理目标为 `backend:8082`。后端镜像使用生产模板。部署时将两个容器接入同一网络，为后端设置 `backend` 网络别名，并注入容器可访问的 MySQL 和 Redis 地址。仓库没有捆绑数据库、Redis 或 MQTT 实例。

## 项目结构

```text
frontend/
  src/                 页面、路由、组件、状态和接口封装
  public/              静态图片、三维模型、解码器与离线模拟器
smartcomunity/
  cmd/                 API 服务入口与 mqtt-sender
  config/              开发、生产和 MQTT 配置模板
  internal/            路由、中间件、业务逻辑、数据模型与物联网接入
  pkg/                 响应封装与通用工具
  sql/                 旧版本数据库迁移脚本
```

## 测试与构建

从仓库根目录执行。前端需先运行 `npm ci`。

```powershell
Push-Location .\smartcomunity
go test ./...
go vet ./...
go build ./...
Pop-Location

Push-Location .\frontend
npm run build
Pop-Location
```

前端构建结果位于 `frontend/dist/`。提交前用 `git status --short` 和 `git diff --cached` 检查文件清单与变更。请将真实配置、证书、数据库备份及运行日志保存在版本库之外。`VITE_` 变量会进入客户端代码，不能用于存储密钥。

### xiaomiserver 自动部署

GitHub Actions 在提交 PR 时检查前后端，`main` 更新后在两项检查通过时部署。
`deploy/xiatiao/` 保存服务器 Docker Compose 和部署脚本。服务器使用
`xiatiao_community` MySQL 库、专用 MySQL 用户、私有 Redis 和持久卷。
实际数据库连接、Redis 密码和 JWT 密钥保存在服务器的 `/opt/xiatiao/runtime.env`。

仓库变量 `XIATIAO_DEPLOY_HOST` 指定服务器地址。仓库 Secrets
`XIATIAO_DEPLOY_SSH_KEY` 和 `XIATIAO_DEPLOY_KNOWN_HOSTS` 用于部署认证。
部署专用账号的 SSH 密钥只允许触发部署。Actions 通过 SSH 按服务器已有提交发送增量 Git bundle，
服务器核对提交 SHA 和 `main` 当前版本，构建成功后检查网站并记录部署版本。
检查通过后保留当前和上一个成功版本，清理这个 Compose 项目退出的旧应用容器以及较早的提交镜像。

部署入口为 [xiatiao 公网前端](https://communitysvc.xyz:8443/)，Nginx 将请求转发到
服务器上的 `127.0.0.1:8188`。

图片存放在现有 MinIO 的独立私有桶 `xiatiao`。新上传的头像和商品图通过应用读取，
资料提交成功后回收已无引用的旧图。垃圾识别图直接在内存中送去识别，支付抓拍在
请求结束时清理，未提交的抓拍由桶的生命周期规则补清。登记底图从私有桶读取。

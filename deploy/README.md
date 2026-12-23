# 部署

## 本机 Docker

```bash
bash deploy/local-update.sh            # 前端 + 后端都重新构建，备份数据库后重启
bash deploy/local-update.sh --skip-web # 只改了后端
```

- 打开 http://127.0.0.1:8080 （端口可在根目录 `.env` 用 `APP_PORT` 改）。变量读根目录 `.env`。
- 前端在本机构建，Go 在本机交叉编译成 Linux 程序，放进 `x-studio-base:local`（Chromium、ffmpeg、中文字体、sqlite3），一次更新几十秒。运行环境只在 `deploy/Dockerfile` 的 base 段改了才重建。
- 数据在卷 `x-studio_app-data`。第一次运行时从 `./data` 复制进去，之后 `./data` 不再使用（还留着当旧备份）。每次更新前把数据库备份到卷里的 `backups/`，保留 10 份。
- 提示词目录 `./prompts` 直接挂进容器，改了不用重建；模板 `templates/` 打在镜像里，改了要跑一次更新。
- 日志：`docker compose logs -f app`；更新过程日志 `.cache/docker-local/update.log`。
- 回到某份备份：`docker compose stop app`，用 `docker run --rm -v x-studio_app-data:/d --entrypoint sh --user 0 x-studio:local -c 'cp /d/backups/<文件> /d/app.db && rm -f /d/app.db-wal /d/app.db-shm && chown 10001:10001 /d/app.db'`，再 `docker compose up -d`。

## 本机 Codex

运营诊断和建议解释，以及商品工作台的原图识别、内容方案推荐，固定调用 Windows 本机已登录的 Codex CLI。工作台生成的套图保存 Codex 通道，后续生图、看图核对、文字检查和单项重做沿用该通道。旧入口的生图仍由「设置 → 通用 → 生图通道」选择，其他旧文案 / 看图接口保持原配置。本机 Codex 使用登录账号的在线服务，不是离线模型。

本机 `.env` 配置（令牌不要提交或放进网页设置）：

```dotenv
LOCAL_CODEX_URL=http://host.docker.internal:8767
LOCAL_CODEX_TOKEN=<随机生成的至少32字符令牌>
LOCAL_CODEX_MODEL=gpt-6-sol
CODEX_BRIDGE_LISTEN=127.0.0.1:8766
```

Windows 需安装并登录 Codex CLI。已配置令牌时，`deploy/local-update.sh` 在 Studio 容器启动后配置本机桥接，并从容器内验证 `LOCAL_CODEX_URL` 的认证健康检查。WSL Docker 在首次更新后会监测本仓库的 Studio 容器，支持直接用 `docker compose up -d` 启动和 `docker compose stop app` 停止；桥接和转发随容器启停，意外退出时自动拉起。日志在 `.cache/local-codex/`，进程退出记录见 `runtime.log`。日志不记录请求正文、参考图或令牌。

当前本机 Docker 在 WSL `Ubuntu-26.04` 中。脚本自动识别 WSL Docker 包装器，启动 `deploy/codex-wsl-relay.py`，将 Docker 主机接口 `172.17.0.1:8767` 的流量通过标准输入输出转到 Windows 回环端口，不修改防火墙。WSL 启动参数仅对含空格的路径加引号；Docker 包装器使用 `--exec` 原样传参，避免容器命令被外层 shell 再次展开。WSL 使用已有 Python 3 标准库；可通过 `.env` 的 `LOCAL_CODEX_WSL_DISTRO`、`LOCAL_CODEX_RELAY_LISTEN` 调整发行版和监听接口。Docker Desktop 可直接使用 `host.docker.internal` 和可达的 Windows 监听地址，按环境配置 URL。

桥接使用独立临时工作目录调用原生 `codex exec`，禁用 shell、浏览器、其他插件等工具；生图仅启用原生图片工具。请求带令牌、串行执行并限制为十分钟，失败不切换到 API。图片仍需满足项目尺寸要求；遮罩作为最后一张参考传入，并在本地恢复保护区域。CLI 不输出图片事件，桥接从 `thread.started` 取得本次会话 ID，任务完成后只读取 `generated_images/<会话ID>` 内唯一的新 PNG；校验目录、文件类型和生成时间，文字中的文件路径不会被当作成品。

结构化识别使用 `/v1/json` 并传入本地参考图；商品识图最多 3 张原图，完整核对最多 8 张参考图。识别建议不会自动写入商品，需在工作台确认。识别或推荐失败可重试，保留上次成功结果；原图、商品资料、店铺或模板变化后，旧内容方案需重新推荐。开发检查使用模拟桥接，不消耗真实 AI 用量。

运营诊断读取近 30 天店铺数据和已填写的商品资料，事实由服务端证据记录提供；缺值保留未知。导入触发诊断需要发起账号仍具备 `ops.advice` 权限。后台任务失败可从「运营建议」重算，失败不会清空已有建议。开发验证使用模拟桥接，实际生成质量仍需人工验收。

## 服务器（照 x-console 的方式）

推送到 `main`（或在 GitHub Actions 页面手动运行 Deploy）时：`go vet` + 编译检查和构建镜像同时跑，镜像推到 `ghcr.io/j0x3n/x-studio:sha-<提交号>`；都成功后 SSH 到服务器，上传 `docker-compose.yml`、`Caddyfile`、`remote-deploy.sh`，跑 `remote-deploy.sh <镜像>`：部署前把数据库 `VACUUM INTO` 备份到卷里的 `backups/`，换镜像，90 秒内 `/login` 不通就自动回退到旧镜像和备份。

现在的服务器：154.17.19.138（和 x-console 同一台），部署用户 `deploy`，目录 `/home/deploy/x-studio`，程序监听 `127.0.0.1:17390`，域名 `studio.xcc.im` 由服务器上的 naive Caddy（`/root/naive/Caddyfile`）反代。这台只有 1 核 2 GB、硬盘很紧，所以：

- 不用 rembg（都走 GPT），像素锁定抠图用普通方式。
- 程序容器内存上限 900 MB（`.env` 里 `XS_MEM_LIMIT` 可改）。
- 只保留当前和上一个版本的镜像。

### GitHub Secrets（仓库 Settings → Secrets and variables → Actions）

| 名称 | 内容 |
| --- | --- |
| `DEPLOY_HOST` | `154.17.19.138` |
| `DEPLOY_USER` | `deploy` |
| `DEPLOY_SSH_KEY` | 和 x-console 共用的部署私钥（服务器上 `/root/xconsole_deploy`） |
| `DEPLOY_DOMAIN` | `studio.xcc.im`（只在第一次生成 `.env` 时用） |
| `AI_API_KEY` | 有值时每次部署都同步进服务器的 `.env`；换 key 改这里再部署。设置时用 Git Bash 或下面的 PowerShell 写法，PowerShell 里没有 grep/cut 会设成空值 |
| `DEPLOY_KNOWN_HOSTS` | 可选，`ssh-keyscan 154.17.19.138` 的输出 |

没配 `DEPLOY_HOST` 时只构建镜像不部署。

在 PowerShell 里从本机 `.env` 设 AI 密钥：

```powershell
gh secret set AI_API_KEY -R j0x3n/x-studio -b ((Select-String -Path .env -Pattern '^AI_API_KEY=(.*)$').Matches[0].Groups[1].Value.Trim())
```

### 服务器上的操作

```bash
cd ~/x-studio
docker compose logs -f app          # 看日志
sh remote-deploy.sh rollback        # 回退到上一次部署前
docker compose exec app ls /app/data/backups
sh remote-deploy.sh restore app-20261022-090000-sha-xxxxxxx.db
```

第一次部署时自动生成 `.env`（随机 `SESSION_SECRET` 和管理员初始密码，在 `.env` 的 `ADMIN_PASSWORD`）。请备份这个文件。

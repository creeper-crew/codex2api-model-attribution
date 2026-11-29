# 安装与更新

发布包面向 Linux amd64。参考实现核对了 Codex2API v3.2.0 的严格账号固定接口；前端集成脚本适配 v3.1.7/v3.2.0 风格的 React 控制台，遇到布局变化会停止并要求人工检查。

## 1. 放置文件

校验同页 `SHA256SUMS.txt` 后解压安装包。将二进制、reference 和其他安装文件放在自己的持久目录，例如 `/opt/codex2api-model-attribution/`。程序文件名为 `codex2api-model-attribution`，需要可执行权限。

`reference/` 是公开的上游指纹数据，包含 LICENSE 和 PROVENANCE。它不是用户检测历史，也不包含账号信息。

## 2. 准备管理认证与专用执行 Key

为当前终端提供自己的 Codex2API 管理密钥环境变量 `CODEX_ADMIN_KEY`。不要把真实值写入项目、命令行参数、版本记录或聊天。

```sh
python3 scripts/bootstrap_key.py --upstream http://127.0.0.1:3007 --output /etc/codex2api-model-attribution/service.env
```

脚本创建或复用名为 `codex2api-model-attribution` 的专用外部调度 Key，校验固定模式，并把管理凭据、专用执行 Key 与其 ID 写到新的 0600 环境文件。输出不会打印密钥；已有环境文件不会被覆盖。

`--upstream` 只允许本机回环根地址。如果控制台在另一台服务器，使用现有 SSH 隧道的本机端口。服务无需获得账号 OAuth 或供应商密钥。

## 3. 独立运行服务

按 `deploy/codex2api-model-attribution.service` 调整本地路径、服务用户和 `--upstream`，配置独立的可写历史目录。管理环境文件由 root 管理，服务本身可以使用非特权用户。

只启动新增的归因服务，监听 `127.0.0.1:13009`，不要重启原 Codex2API。健康检查为本机 `/healthz`。

## 4. 接入现有控制台

把 `deploy/caddy-route.example` 中的两个归因处理规则放到现有控制台路由内、一般管理 API 转发规则之前。保留原站点的登录、其他 API 和静态资源路由。校验配置后使用 Caddy graceful reload。

```sh
python3 scripts/integrate_console.py --frontend /path/to/codex2api/frontend
```

脚本只修改指定前端源码：增加页文件、路由、侧边栏菜单和三种语言名称。页面通过可信同源 iframe 接收当前控制台认证，密钥不经过 URL，不单独持久化。

在该前端项目内按其原锁文件安装依赖并构建。保留旧前端 hash 资源，原子切换静态发布目录。现有控制台也可以继续使用 `codex2api:admin_key` 的 sessionStorage 集成方式。

默认例子使用 `/codex2api/` 前缀。其他前缀需要对应调整反代；客户端归因 API 路径从当前 iframe URL 推导。入口为 `<控制台前缀>/model-attribution`。

## 更新指纹库

先在线备份归因 SQLite 数据库和当前指纹元数据。确认没有正在采样的归因任务，暂停或重启的对象仅为独立归因服务，原 Codex2API 保持运行。

```sh
./codex2api-model-attribution --import-reference --data-dir /var/lib/codex2api-model-attribution --bank-dir /path/to/new/reference
```

该命令只验证和原子激活指纹数据，不监听端口、不发模型请求，也不修改检测与定时数据库。新版本会保留旧指纹目录，历史和等待中的任务仍绑定原版本。数据目录及新增文件应归独立服务用户所有。

## 数据和回退

历史与计划位于 `<data-dir>/history.db`，采用 SQLite WAL。在线备份需使用 SQLite backup 接口，不能只复制正在写入的单个 db 文件。升级或回退要保留历史库与所有已被任务引用的指纹版本。

回退时恢复本扩展的旧二进制和 `library/current.json`，必要时恢复控制台静态目录指针及本次新增反代规则。无需停止原 Codex2API。

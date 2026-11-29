# Codex2API 模型归因与历史

为现有 Codex2API 控制台增加“模型归因”侧边栏入口。支持按独立账号选择模型、后台检测、每日/间隔计划、SQLite 历史、原始回复、JSON 导出与逐次首字时间 / 输出 tokens/s。

[下载发布包](https://github.com/creeper-crew/codex2api-model-attribution/releases/latest) · [安装说明](DEPLOYMENT.md) · [CPA 原生插件](https://github.com/creeper-crew/cpa-model-detector)

当前版本 **0.1.0**，使用 lm-detector 提交 `643587185bf9c54b0c94ec6b2bed600f764177ec` 的 **77 个参考身份**，数据构建于 2026-11-25。新库包含 GPT-6.2 Astra/Sol、Muse Ember 等身份。精确数据版本见 `reference.lock.json`。

## 检测流程

**选择单个账号和模型 → ciallo 初筛 → 收到回复后等待 300 秒 → lm-detector 指纹归因。**

- 初筛的任何回复都只记录现象，继续后续归因。
- 默认三次，支持 1–30 次；超过三次按每三条一组分别评分。
- 一两条有效样本只显示候选排名，不显示未经校准的置信度。
- 每个任务固定指纹版本；旧数据和历史保留，不因升级被覆盖。
- 默认 Asia/Shanghai 每日计划或分钟间隔；编辑、启停、删除、撤销删除。撤销后恢复为停用。
- 首字时间从发出推理请求开始；tokens/s 使用可见文本的观测时段与上游 token 用量。缺失用量或只收到一个缓冲块时显示不可用。

归因结果是参考库内的模型指纹比较，不能作为推理能力分数；参考库外型号和别名需要结合原始回答判断。

## 精确账号接入

目标为支持外部调度固定账号的 Codex2API **v3.2.0+**。服务通过管理 API 读取账号及该账号的文本模型目录，不导出或复制供应商的 OAuth / API 凭据。

真正的模型请求使用一个专用 Key，开启 `limits.external_scheduler`，并设置 `X-Codex2API-Account-ID`。执行前重新核对 Key 原值、启用状态和固定模式，响应必须回显相同账号 ID。来源、模型或模式变化时停止，不切换账号。

普通 Key 会忽略固定账号头，不能用来代替。安装脚本会通过不产生模型回答的请求校验固定账号契约。

## 服务与控制台

归因服务独立运行，仅监听回环地址，保留原 Codex2API 主服务。通过反代增加归因 API 与静态页面，再在现有前端添加路由和菜单；无需停止、替换或重启 Codex2API。

本仓库只提供本扩展及可审查的前端集成脚本，不包含 Codex2API 整站源码、私人服务器配置、真实账号或历史数据库。运行所需管理凭据和专用 Key 由自己的环境文件提供，不进入网页或检测历史。

## 开发验证

需要 Go 1.26。核心使用纯 Go SQLite：

```sh
go test ./...
go vet ./...
node --check internal/app/web/app.js
node --test scripts/ui.test.cjs
CGO_ENABLED=0 go build -trimpath -ldflags='-s -w' -o dist/codex2api-model-attribution ./cmd/codex2api
```

设置 `CPA_DETECTOR_TEST_DATA` 为发布包中的 `reference/` 后，可运行完整模拟账号与真实指纹的集成测试。兼容测试另可设置 `CPA_DETECTOR_LEGACY_TEST_DATA` 为旧 66 身份库目录。测试不会调用真实模型来源。

授权与归因来源见 `LICENSE` 和 `THIRD_PARTY_NOTICES.md`。

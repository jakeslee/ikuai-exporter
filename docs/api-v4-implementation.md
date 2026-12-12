# API v4 实现与验证记录

首次验证于 2026-10-05，旧指标兼容开关于 2026-10-06 更新。

## 2026-10-06 旧指标兼容输出

新增 `--legacy-metrics` / `IKUAI_LEGACY_METRICS` / YAML `metrics.legacy`，默认 true，仅影响 v4。每轮 REST DTO 分别生成新指标与兼容指标，复用请求、认证、分页、过滤和预算；旧 Action 路径未修改。关闭开关后不生成兼容样本。

兼容格式的 18 组指标与原版本 all/partial/failed/system 四组 golden 完整对比通过。配置优先级、过滤与 IP 去重、历史接口时间算法、协议失败合并、分页失败、终端消失和请求数量均有测试。全量 race、vet、构建通过。新指标的单位修正不用于旧指标；具体历史行为及元数据标签见 README 的“旧指标兼容开关”。

在已授权 HTTPS 设备（固件 4.0.308）上启用五个模块：默认模式实际输出 17 组旧指标；设备 cputemp 为空，按旧逻辑不输出 CPU 温度。显式关闭后旧指标为 0 组。两种模式五个模块均成功、scrape_success=1，每轮均 7 次 REST GET（IPv4 三页），耗时约 0.506/0.420 秒。未调用 Action、未修改设备，测试进程已退出。

## 已实现

- 未指定 API 版本、版本为空：保留旧 Action 登录和采集、CLI/env 别名、默认模块、旧指标和 Dashboard。
- `--api-version=v4`、`IKUAI_API_VERSION=v4` 或显式 YAML `ikuai.api_version: v4`：启用 Bearer REST API；未知非空版本启动即失败。
- CLI > env > 显式 YAML 的新版本选择优先级；显式空版本可以覆盖低优先级 v4。Token 出现、请求失败均不触发协议切换。
- v4 系统、逻辑接口、IPv4/IPv6 终端和物理网卡采集。默认系统和逻辑接口，其他模块按需启用。
- 每次 `/metrics` 实时采集，不后台轮询，不缓存业务指标；同一抓取使用一个 Token 快照。
- 单请求/整体预算、跨 scrape 共享 API 并发上限、分页和响应大小限制、HTTP scrape 数量限制及响应写入截止时间。
- 完整分页失败时不输出该协议的部分终端数据；其他模块独立输出和报告状态。空列表与失败不同。
- REST DTO、归一化、快照指标和调度分层；新指标的异常字段省略并标记模块失败，`--` 等合法无值不伪造 0；旧兼容指标保留旧默认行为。
- Token 文件限制 64 KiB、只读普通文件（支持符号链接）、每次抓取重读、Unix 非阻塞打开防止 FIFO 替换挂起。凭证不进入日志。
- 两种模式的 `/healthz`、`/readyz`、可配置监听地址及优雅退出。
- 独立 v4 配置/Compose/Prometheus/告警样例、新 Grafana Dashboard；旧 Dashboard 原文件保留。
- CI 和发布前的独立模块 race/vet/build 检查。

代码组织与审阅稿略有收敛：配置 flag 注册与校验集中于 `internal/config`，版本选择在 `cmd.newHandler`，而非额外创建仅转发的 backend 包；新指标定义集中于 `internal/collector/snapshot.go`，兼容指标由 `internal/collector/legacy.go` 编码，转换仍按系统、接口和终端分文件。REST 契约测试的输入使用本地 httptest 构造，legacy 使用冻结的 JSON fixture 和 Prometheus golden。采集行为和兼容边界与方案一致。

## 已通过的验证

在本 worktree 中执行：

```sh
GOWORK=off go test -race ./...
GOWORK=off go vet ./...
GOWORK=off go build ./...
GOWORK=off GOOS=linux GOARCH=amd64 CGO_ENABLED=0 go build ./...
GOWORK=off GOOS=linux GOARCH=arm64 CGO_ENABLED=0 go build ./...
GOWORK=off GOOS=linux GOARCH=386 CGO_ENABLED=0 go build ./...
```

主要测试覆盖：原启动/env 有效配置、明确/空/未知 API 版本、旧 Action-only 与新 REST-only 请求、旧指标 golden、会话恢复、认证失败、完整/失败分页、去重、单位与 CPU 首项、缺失值、Token 轮换与限长、TLS/CA、取消、并发、限流、慢读客户端、终端消失与 Counter reset。

Prometheus 官方 v3.5.0 临时工具已核对官方下载校验值，以下检查通过；工具执行后已删除，无系统安装：

```sh
promtool check config examples/prometheus-v4.yaml
promtool check rules examples/alerts-v4.yaml
promtool test rules examples/alerts-v4.test.yaml
```

v4 Dashboard 沿用原版 12 个面板的布局和显示设置。已在本地 Prometheus 3.5.0 和 Grafana 11.6.0 使用仅含 v4 指标的模拟数据验证 20 条查询，核对了 job 和 instance 筛选、表格列、双向流量图，以及启用和关闭名称与备注标签时的显示。

## 实机验证结果与发布限制

设备固件 `4.0.308`。同一 Key、同一路径：HTTP 返回 Nginx HTML 403；HTTPS 不带 Key 返回 JSON 401（Missing authorization token），携带提供的 Key 返回 JSON 200。因此 Key 有效，问题是本设备的 HTTP API 入口限制。此前仅验证 HTTP，遗漏了 HTTPS 对照，现已更正结论。

HTTPS 下 system、interfaces-status、interfaces-physical、clients-online、clients-ip6-online 五个接口均成功。证书为自签名，实测显式使用 `--insecure-skip=true`；也可配置受信任证书/CA。代码不会自动修改 URL 或跳过 TLS 校验。

实机 IPv4 `signal` 返回 integer，文档为 string。该字段不采集，已移除 DTO 对它的类型依赖，保留 hostname/termname 独立解码，并补充两种协议的字符串、数字、null 回归测试。修正后重新通过全量 race、vet 和构建。

新二进制启用全部五个模块、page-size=10，连续两次 `/metrics` 均 HTTP 200、scrape_success=1、五个 collector_success=1，所有 API 请求 result=success。两次耗时约 0.455/0.422 秒；IPv4 23 条分三页，IPv6 6 条一页。数量随时间变化。测试进程已退出，未记录凭证或终端明细。之前 HTTP 403 也已覆盖故障状态指标、无旧接口回退和无伪造业务值。

因此保留以下边界：

- IPv4 在线终端实时速率单位尚未证实，暂不导出对应新 bytes_per_second；兼容指标保留原始速率值，累计字节和连接数支持。
- 逻辑接口 packet/drop 累计与 reset 语义尚未证实，暂不导出这两组 Counter。
- 内存依照文档 KB 使用常见 KiB 口径 ×1024，尚未与本设备硬件数据交叉验证。
- 最低固件、许可要求、Token 生命周期、设备 Counter reset 和大规模终端开销尚未实机验证。
- 本次未发布镜像、未部署到生产、未修改路由器配置。

## 使用与回退

旧启动命令直接使用新二进制仍走旧接口，无需新参数。v4 试运行示例（Token 文件由用户自行提供）：

```sh
GOWORK=off go build -o ikuai-exporter .
./ikuai-exporter server \
  --api-version=v4 \
  --url https://10.0.1.253/ \
  --insecure-skip=true \
  --token-file /run/secrets/ikuai_api_token \
  --web.listen-address 127.0.0.1:9091
```

需要终端和物理网卡时增加：

```text
--modules system,interfaces,clients_ipv4,clients_ipv6,physical
```

回退旧 API：清除所有来源的版本选择，或显式 `--api-version=""` 覆盖；恢复原用户名密码和旧 Dashboard。相同新二进制即可运行旧采集链路。

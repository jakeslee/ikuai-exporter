# iKuai Exporter
![GitHub Release](https://img.shields.io/github/v/release/jakeslee/ikuai-exporter?include_prereleases)

一个用于获取采集爱快路由的统计数据，并导出为 Prometheus 格式的 Exporter。


### 版本

|     版本     | 爱快版本 |              描述              |
|:----------:|:----:|:----------------------------:|
| \>= v0.3.0 | 4.0+ | 支持 iKuai 4.0 版本，不保证兼容 3.0 版本 |
|   v0.2.x   | 3.x  |       支持 iKuai 3.0 版本        |

### 兼容升级

未设置 API 版本或显式设置为空时，继续使用旧 `/Action/login`、`/Action/call` 接口，保留原有用户名密码、默认模块、指标及 Dashboard。Token 不会触发自动切换。`v4` 指新的 REST API 协议，不表示路由器固件版本；原 SDK 名称中的 V4 也不等于 REST API。

显式启用 API v4 时，默认同时输出原有指标和新的 v4 指标；可用 `--legacy-metrics=false` 关闭旧指标兼容输出。两套指标复用同一轮 REST 数据，不额外请求 Action API。

### 部署

部署下面的容器，配置容器环境变量，设置爱快地址和登录密码。

```shell
docker pull ghcr.io/jakeslee/ikuai-exporter:latest
# or
docker pull docker.io/jakes/ikuai-exporter:latest
```

使用 docker-compose 部署：

```yaml
services:
    ikuai-exporter:
        image: ghcr.io/jakeslee/ikuai-exporter:latest
        restart: always
        environment:
            IKUAI_URL: "http://10.0.1.253"
            IKUAI_USERNAME: "test"
            IKUAI_PASSWORD: "test123"
        ports:
            - "9090:9090"
```

部署完成后，访问 `http://IP:9090/metrics` 验证运行情况。

接下来将 exporter 的采集地址 IP 配置到 Prometheus 的 `scrape_configs` 中就可开始使用。

详细配置和 Grafana 配置示例可以参考使用[样例](https://blog.imoe.tech/2022/12/25/48-use-ikuai-exporter-to-gather-metrics/)，最新的演示 Dashboard 在[这里](https://github.com/jakeslee/ikuai-exporter/raw/refs/heads/master/examples/grafana-dashboard.json)。

### 参数说明

运行 `ikuai-exporter server [flags]` 启动服务。配置优先级从高到低为命令行参数、环境变量、显式加载的 [YAML 文件](examples/config.yaml)、默认值。表中的 YAML 键用点号表示嵌套层级。命令行和环境变量中的列表用逗号分隔。

#### 通用参数

| 命令行参数 | 环境变量 | YAML 键 | 默认值 | 说明 |
|---|---|---|---|---|
| `--api-version` | `IKUAI_API_VERSION` | `ikuai.api_version` | 空 | 空值使用旧 Action API，`v4` 启用 REST API。其他值会导致启动失败 |
| `--config.file` | — | — | 不加载 | 指定 YAML 文件路径 |
| `--web.listen-address` | `IKUAI_WEB_LISTEN_ADDRESS` | `web.listen_address` | `:9090` | Exporter HTTP 监听地址 |
| `-l`、`--level` | `IKUAI_LEVEL` | `log.level` | `info` | 日志级别 |
| `--modules` | `IKUAI_MODULES` | `collectors.enabled` | 见下表 | 选择采集模块 |
| `-h`、`--help` | — | — | — | 显示命令帮助并退出 |

显式设置 `--api-version=""` 或空的 `IKUAI_API_VERSION` 可覆盖低优先级的 `v4`。认证失败、HTTP 404 或固件版本变化都不会触发 API 自动切换。

#### 采集模块

| 采集内容 | Action 模块 | Action 默认 | v4 模块 | v4 默认 |
|---|---|---|---|---|
| 系统状态 | `sysStat` | 开启 | `system` | 开启 |
| 逻辑接口 | `interfaceInfo` | 开启 | `interfaces` | 开启 |
| 在线终端 | `lanDevice` | 开启 | `clients_ipv4`、`clients_ipv6` | 关闭 |
| 物理网卡 | — | — | `physical` | 关闭 |

v4 也接受旧模块名，`lanDevice` 同时启用 IPv4 和 IPv6 终端采集。v4 遇到未知模块或空列表会拒绝启动。旧接口保留原有的过滤和回退行为。

#### 旧 Action API

建议使用只读账号。表中括号内为仍受支持的旧环境变量别名。

| 命令行参数 | 环境变量 | YAML 键 | 默认值 | 说明 |
|---|---|---|---|---|
| `--url` | `IKUAI_URL`（`IK_URL`） | `ikuai.url` | `http://10.0.1.253` | 路由器地址 |
| `-u`、`--username` | `IKUAI_USERNAME`（`IK_USER`） | `ikuai.username` | `test` | 登录用户名 |
| `-p`、`--password` | `IKUAI_PASSWORD`（`IK_PWD`） | `ikuai.password` | `test123` | 登录密码 |
| `--timeout` | `IKUAI_TIMEOUT` | `ikuai.timeout` | `2` | 单次请求超时，单位为秒 |
| `--insecure-skip` | `IKUAI_INSECURE-SKIP` | `ikuai.tls.insecure_skip_verify` | `true` | 跳过 TLS 证书校验。旧环境变量名中含连字符 |

#### REST API v4 连接与认证

| 命令行参数 | 环境变量 | YAML 键 | 默认值 | 说明 |
|---|---|---|---|---|
| `--url` | `IKUAI_URL`（`IK_URL`） | `ikuai.url` | 必填 | 路由器 HTTP(S) 地址，不附加 API 路径 |
| `--token` | `IKUAI_TOKEN` | `ikuai.token` | 空 | 与 Token 文件二选一。只填原始值，不加 `Bearer` 前缀 |
| `--token-file` | `IKUAI_TOKEN_FILE` | `ikuai.token_file` | 空 | 每次采集重新读取，读取失败时不会复用旧 Token |
| `--ca-file` | `IKUAI_CA_FILE` | `ikuai.tls.ca_file` | 系统 CA | 指定 PEM 格式的 CA 证书文件 |
| `--insecure-skip` | `IKUAI_INSECURE_SKIP` | `ikuai.tls.insecure_skip_verify` | `false` | 设为 `true` 跳过 TLS 证书校验 |

#### REST API v4 采集限制

| 命令行参数 | 环境变量 | YAML 键 | 默认值 | 说明 |
|---|---|---|---|---|
| `--request-timeout` | `IKUAI_REQUEST_TIMEOUT` | `ikuai.request_timeout` | `2s` | 单次请求超时，不能超过整次采集超时 |
| `--scrape-timeout` | `IKUAI_SCRAPE_TIMEOUT` | `scrape.timeout` | `8s` | 一次 `/metrics` 采集的总超时 |
| `--api-concurrency` | `IKUAI_API_CONCURRENCY` | `scrape.api_concurrency` | `2` | 所有采集共享的 API 请求并发上限 |
| `--max-requests-in-flight` | `IKUAI_MAX_REQUESTS_IN_FLIGHT` | `web.max_requests_in_flight` | `2` | 同时处理的 `/metrics` 请求数上限 |
| `--response-max-bytes` | `IKUAI_RESPONSE_MAX_BYTES` | `scrape.response_max_bytes` | `16777216` | 单次 API 响应的字节上限（16 MiB） |
| `--page-size` | `IKUAI_PAGE_SIZE` | `clients.page_size` | `500` | 每页终端记录数 |
| `--max-pages` | `IKUAI_MAX_PAGES` | `clients.max_pages` | `20` | 每种 IP 协议的最大页数 |
| `--max-clients` | `IKUAI_MAX_CLIENTS` | `clients.max_clients` | `10000` | 每种 IP 协议的最大终端记录数 |

v4 也接受以秒为单位的 `--timeout` 和 `IKUAI_TIMEOUT`。同一配置来源中，带时间单位的 `--request-timeout` 或 `IKUAI_REQUEST_TIMEOUT` 优先。

#### REST API v4 终端筛选与指标

| 命令行参数 | 环境变量 | YAML 键 | 默认值 | 说明 |
|---|---|---|---|---|
| `--allow-ips` | `IKUAI_ALLOW_IPS` | `clients.allow_ips` | 不限制 | 仅保留匹配指定 IP 地址或 CIDR 的终端 |
| `--allow-macs` | `IKUAI_ALLOW_MACS` | `clients.allow_macs` | 不限制 | 仅保留匹配指定 MAC 地址的终端 |
| `--include-comment` | `IKUAI_INCLUDE_COMMENT` | `clients.include_comment` | `true` | 为终端和逻辑接口的新指标导出 `comment` 备注标签 |
| `--include-display-name` | `IKUAI_INCLUDE_DISPLAY_NAME` | `clients.include_display_name` | `false` | 为 `ikuai_client_info` 导出 `display_name` 设备名称标签 |
| `--legacy-metrics` | `IKUAI_LEGACY_METRICS` | `metrics.legacy` | `true` | 同时输出旧版兼容指标 |

同一筛选列表内匹配任意一项即可。IP 和 MAC 列表都非空时，终端须同时满足两项条件。`ikuai_clients_reported` 仍显示完整分页后、筛选前的 API 总数。

备注可能含有用户数据，并会存入 Prometheus。旧兼容指标始终保留原有备注。要完全停止导出备注，请同时设置 `--include-comment=false` 和 `--legacy-metrics=false`。

### 显式启用 REST API v4

将 `IKUAI_API_VERSION` 设为 `v4`，并将 `IKUAI_URL` 设为路由器的 HTTP(S) 地址，不要附加 `/api/v4.0`。REST 模式没有默认路由器地址。以下两种方式任选一种，Token 只填写原始值，Exporter 会自动添加 `Bearer` 前缀。

#### 直接通过环境变量传入 Token

无需挂载文件。以下 Bash 示例从终端静默读取 Token，避免把它写进命令历史。

```bash
export IKUAI_API_VERSION=v4
export IKUAI_URL=https://router.example.internal
read -rsp 'iKuai API Token: ' IKUAI_TOKEN && echo
export IKUAI_TOKEN
ikuai-exporter server
```

使用 [Compose 环境变量示例](examples/compose-v4-env.yaml) 时，先按上例设置并导出环境变量，再用 `docker compose -f examples/compose-v4-env.yaml up -d` 启动。Token 在进程启动时读取，更新后需重启进程或用新环境变量重新创建容器。

#### 从文件读取 Token

需要在线轮换凭证时，建议将 Token 保存在只有运行用户可读的文件中，并使用 [Compose Secret 示例](examples/compose-v4.yaml) 或以下命令。

```sh
IKUAI_API_VERSION=v4 \
IKUAI_URL=https://router.example.internal \
IKUAI_TOKEN_FILE=/run/secrets/ikuai_api_token \
ikuai-exporter server
```

也可以显式传入参数：

```sh
ikuai-exporter server --api-version=v4 \
  --url=https://router.example.internal \
  --token-file=/run/secrets/ikuai_api_token \
  --web.listen-address=:9091
```

#### 配置说明

`token` 和 `token_file` 同时生效会导致启动失败。使用 `IKUAI_TOKEN` 时，请移除 `IKUAI_TOKEN_FILE` 和 `--token-file`。如果通过 `--config.file examples/config.yaml` 加载[完整 YAML 示例](examples/config.yaml)（不会自动加载），还需删除其中的 `ikuai.token_file`，或设置 `IKUAI_TOKEN_FILE=""` 覆盖它。

两个 Compose 示例都将容器端口 9090 映射到宿主机 9091，便于与旧实例并行验证。部署前请使用支持 API v4 的镜像标签或自行构建镜像，并设置实际路由器地址及凭证。

若 API 返回 Nginx 的 HTML 403，先核对 URL 协议：在固件 4.0.308 的实测设备上，同一个有效 Key 通过 HTTP 返回 403，通过 HTTPS 正常。不能仅由 HTML 403 判断 Key 错误。自签名证书应配置信任 CA（`--ca-file`），或显式使用 `--insecure-skip=true` 跳过校验；v4 默认验证证书。详见[实机验证记录](docs/api-v4-implementation.md)。

### 旧指标兼容开关

API v4 默认 `legacy-metrics=true`：同一个 `/metrics` 同时输出旧名称（例如 `ikuai_cpu_usage_ratio`、`ikuai_network_send_bytes`）和新名称（例如 `ikuai_system_cpu_usage_ratio`、`ikuai_system_transmit_bytes_total`）。关闭兼容输出任选一种方式：

```sh
# 在现有 v4 启动命令中增加：
--legacy-metrics=false

# 或设置环境变量：
export IKUAI_LEGACY_METRICS=false
```

```yaml
metrics:
  legacy: false
```

优先级为 CLI > 环境变量 > 显式 YAML > 默认 true。此开关不选择 API 版本，也不影响旧 Action 模式的指标。

兼容输出保留旧名称、类型和标签，并延续旧计算约定：

| 项目 | 兼容指标的行为 |
|---|---|
| CPU | `id="core/0"` 对应返回数组第一项，其余按原索引递增；温度只取第一项 |
| 内存 | `ikuai_memory_*_bytes` 保留接口原始数值，不乘 1024；usage=total−available |
| 速率 | `ikuai_network_*_kbytes_per_second` 保留接口原值，不因旧名称做单位换算；包括 IPv4 终端速率 |
| 在线时长 | `ikuai_uptime` 保留 Counter 类型；接口沿用 now−updatetime，不能据此认定真实链路在线时长 |
| 接口默认值 | 缺少检测结果时旧 `ikuai_up` 为 1、uptime 为 0；连接数 `--` 或解析失败为 0 |
| 终端身份 | `id="device/<IP>"`，同 IP 保留过滤后的第一条；新指标仍按 IP+MAC 区分 |
| 名称与备注 | 旧 info 指标始终保留 hostname/comment 标签和值，不受新指标的可选标签开关控制 |
| 采集状态 | `ikuai_exporter_metrics_collector_status` 的 0 表示成功、1 表示失败；IPv4/IPv6 合并为 lanDevice，host 仅在全部已启用旧模块失败时为 0；physical 不计入旧状态 |

IP/MAC 过滤同时作用于两套输出。缺失的业务字段不补零；API 或分页失败不会输出该协议的旧业务数据。`verstring` 从 REST 响应读取，未提供时标签为空。兼容保证输出契约和转换算法，不保证不同接口或固件的原始数据相同，累计值可能在切换 API 后重置。

兼容开关不自动启用额外采集模块。若需要旧 Dashboard 的终端面板，在 v4 命令中设置 `--modules=system,interfaces,clients_ipv4,clients_ipv6`，或沿用旧模块名 `--modules=sysStat,lanDevice,interfaceInfo`。默认仍只采集 system、interfaces。

### REST 采集及指标

访问 `/metrics` 触发实时采集，无后台轮询、无跨抓取业务数据缓存。请求超时不得超过整次预算；Prometheus 的 `X-Prometheus-Scrape-Timeout-Seconds` 可进一步缩短预算并保留 0.5 秒输出时间。分页顺序读取，受总预算和数量上限约束。分页失败或截断时，该协议本次终端业务指标全部省略，其他模块继续输出。

| 指标 / 入口 | 含义 |
|---|---|
| Prometheus `up` | Exporter 的 HTTP 指标响应是否可获取 |
| `ikuai_scrape_success` | 本次全部已启用模块是否完整成功 |
| `ikuai_collector_success{collector}` | 单模块是否完整成功 |
| `ikuai_collector_duration_seconds{collector}` | 本次模块耗时 |
| `ikuai_collector_truncated{collector}` | 是否因本地页数/数量上限截断 |
| `ikuai_collector_last_success_timestamp_seconds{collector}` | 进程内上次完整成功时间，尚无成功则省略 |
| `ikuai_api_requests_total{endpoint,result}` | 实际 REST 请求次数 |
| `ikuai_api_request_duration_seconds{endpoint}` | REST 请求时延直方图 |
| `/healthz`、`/readyz` | 服务健康与初始化就绪，不请求路由器 |

上游失败通常仍返回 HTTP 200，并使用上述状态指标表达失败；Exporter 过载等本地错误返回非 2xx。`go_*`、`process_*` 和构建信息描述 Exporter 自身。

新的 REST 指标按 `ikuai_system_*`、`ikuai_interface_*`、`ikuai_client_*`、`ikuai_physical_interface_*` 区分实体。CPU 标签为 `cpu="all"` 及 `0,1,...`，速率单位为 bytes/s，累计字节为 `_bytes_total`，uptime 为秒数 Gauge。接口检测更新时间直接输出 timestamp，不推算接口在线时长。缺失或不支持的值省略，不能将“没有样本”当作 0。

当前内存字段按文档 KB 解释为 1024 bytes，仍需针对目标固件核对；新指标不输出未确认单位的 IPv4 终端瞬时速率，以及未确认累计语义的接口包数/丢包数。旧兼容速率按上表保留原值。这些新语义仅影响显式启用的 REST 指标，不改旧指标的单位、类型或 CPU 索引。

### Prometheus、Dashboard 和回退

[Grafana v4 Dashboard](examples/grafana-dashboard-v4.json) 沿用[原版 Dashboard](examples/grafana-dashboard.json) 的 12 个面板和布局，只查询 v4 指标，设置 `--legacy-metrics=false` 后仍可使用。两版 UID 不同，可同时导入。旧版仍适用于 Action 模式和开启兼容输出的 v4 模式。

按 [Prometheus job 示例](examples/prometheus-v4.yaml) 配置采集，可搭配[告警规则](examples/alerts-v4.yaml)。导入 v4 Dashboard 后选择 Prometheus 数据源、job 和 instance。默认模块只提供系统和接口数据。要显示终端流量、设备名称和备注，可在 v4 启动命令中加入以下参数：

```sh
--modules=system,interfaces,clients_ipv4,clients_ipv6 \
  --include-display-name
```

使用任一 v4 Compose 示例时，设置以下环境变量并重新创建容器，即可启用终端流量采集：

```sh
export IKUAI_MODULES=system,interfaces,clients_ipv4,clients_ipv6
```

“流量统计”和“公网流量统计”分别以 IP 和 interface 为首列，后面依次为备注、上传、下载。备注来自 `ikuai_client_info` 和 `ikuai_interface_info` 的 `comment` 标签。默认显示设备上报的备注。接口流量记录的备注为空时，使用同名接口的线路检测备注。关闭备注或设备未填写时，备注列显示 `—`。

IPv4 终端速率由累计字节的 `rate()` 计算，至少需要两个采样点。IPv6 使用设备上报的瞬时速率。公网流量面板只显示接口检测成功的逻辑接口。

升级时先保留旧启动参数并确认旧 Dashboard 正常。需要迁移 REST 时另起实例、使用不同端口与独立 job，核对路由器支持情况和指标后再切换。路由器固件版本不等于 API 支持承诺，Token 获取和授权以设备自身设置为准。

退回旧接口可使用同一个二进制：清除所有来源中的 v4 配置，或用最高优先级 `--api-version=""` 覆盖；恢复原用户名密码、旧模块及旧 job/Dashboard 后重启。旧环境变量别名无需更换。

本地验证命令：

```sh
GOWORK=off go test -race ./...
GOWORK=off go vet ./...
GOWORK=off go build ./...
promtool check config examples/prometheus-v4.yaml
promtool check rules examples/alerts-v4.yaml
promtool test rules examples/alerts-v4.test.yaml
```

默认测试只使用本地 `httptest` 和脱敏 fixture，不连接实际路由器。旧模式 golden 固定了名称、类型、标签、原始单位与部分失败行为；新旧实现都可在关闭工作区依赖的情况下独立构建。

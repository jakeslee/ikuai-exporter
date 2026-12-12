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

登录的帐号密码建议创建一个只读用户使用。

```bash
Run metrics endpoint

Usage:
ikuai-exporter server [flags]

Flags:
    -h, --help                  help for server
        --insecure-skip         Skip iKuai certificate verification (default true)
    -l, --level string          Log level (default "info")
        --modules strings       The modules to be collected. (default [sysStat,lanDevice,interfaceInfo])
    -p, --password string       The password for the user on iKuai (default "test123")
        --timeout int           The timeout (seconds) for a request to iKuai API.  (default 2)
        --url string            iKuai URL (default "http://10.0.1.253")
    -u, --username string       iKuai username (default "test")

```

| 变量名           | 说明           | 默认值 |
|:------------ |:-------------|:----- |
| modules      | 采集模块         | sysStat,lanDevice,interfaceInfo |
| insecure-skip | 跳过证书验证       | true |
| timeout      | 请求超时时间（单位：秒） | 2 |

从 v0.2.1 开始，可以使用环境变量来设置上面的参数，格式为 `IKUAI_XXX`，如 `IKUAI_URL=http://10.0.1.253` 或 `IKUAI_USERNAME=test`。

下面的旧环境变量别名继续支持，升级无需替换。

| 变量名     | 说明     |
|:------- |:------ |
| IK_URL  | 爱快地址   |
| IK_USER | 爱快登录用户 |
| IK_PWD  | 爱快登录密码 |


### 显式启用 REST API v4

使用支持官方 REST API 的路由器，准备 API Token。URL 必须为实际路由器的 HTTP(S) origin（不要附加 `/api/v4.0`），REST 模式没有默认路由器地址。建议将 Token 保存在只有运行用户可读的文件中，文件仅包含 Token 本身，不带 `Bearer` 前缀。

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

[完整 YAML 示例](examples/config.yaml) 通过 `--config.file examples/config.yaml` 加载，不自动发现配置文件。[Compose 示例](examples/compose-v4.yaml) 使用文件 Secret，容器端口 9090 映射到宿主机 9091，便于与旧实例并行验证。示例镜像标签应替换成包含此次实现的已发布版本，或你自己构建的镜像；部署前替换示例 URL 并准备 Token 文件。

若 API 返回 Nginx 的 HTML 403，先核对 URL 协议：在固件 4.0.308 的实测设备上，同一个有效 Key 通过 HTTP 返回 403，通过 HTTPS 正常。不能仅由 HTML 403 判断 Key 错误。自签名证书应配置信任 CA（`--ca-file`），或显式使用 `--insecure-skip=true` 跳过校验；v4 默认验证证书。详见[实机验证记录](docs/api-v4-implementation.md)。

新增版本参数按 CLI > `IKUAI_API_VERSION` > YAML `ikuai.api_version` 取值。只有 `v4` 启用 REST；空值使用旧接口，空 CLI/env 能覆盖低优先级的 v4。其他值（包括 `legacy`、`v3`、`rest`）启动报错。两条路径不会按认证失败、404 或固件版本自动切换。

| REST 设置 | CLI / 环境变量 | 默认值 |
|---|---|---|
| API 版本 | `--api-version` / `IKUAI_API_VERSION` | 空，使用旧接口 |
| 旧指标兼容 | `--legacy-metrics` / `IKUAI_LEGACY_METRICS` | `true`，仅作用于 v4 |
| Token 文件 | `--token-file` / `IKUAI_TOKEN_FILE` | 必须与 token 二选一 |
| Token | `--token` / `IKUAI_TOKEN` | 无；优先使用文件 |
| 请求超时 | `--request-timeout` / `IKUAI_REQUEST_TIMEOUT` | `2s` |
| 整次采集超时 | `--scrape-timeout` / `IKUAI_SCRAPE_TIMEOUT` | `8s` |
| API 并发上限 | `--api-concurrency` / `IKUAI_API_CONCURRENCY` | `2`，所有抓取共享 |
| 同时抓取上限 | `--max-requests-in-flight` / `IKUAI_MAX_REQUESTS_IN_FLIGHT` | `2` |
| 单响应字节上限 | `--response-max-bytes` / `IKUAI_RESPONSE_MAX_BYTES` | `16777216` |
| 分页大小 / 页数 / 终端数上限 | `--page-size` / `--max-pages` / `--max-clients` | `500` / `20` / `10000`，每协议独立 |
| CA 文件 | `--ca-file` / `IKUAI_CA_FILE` | 使用系统 CA |
| HTTP 监听地址 | `--web.listen-address` / `IKUAI_WEB_LISTEN_ADDRESS` | `:9090` |

REST 默认校验 TLS 证书，可配置 CA。显式 `--insecure-skip=true` 才跳过校验；旧接口继续保留原 TLS 默认值。Token 文件在每次采集开始重新读取，更新文件即可轮换凭证；读取失败不会复用旧 Token。新参数采用 CLI > 环境变量 > 文件 > 默认值；已有参数继续保留原 CLI/env 优先级及旧别名。

REST 默认启用 `system,interfaces`。可使用 `--modules=system,interfaces,clients_ipv4,clients_ipv6,physical` 显式启用终端和物理网卡。旧模块名映射为 `sysStat→system`、`interfaceInfo→interfaces`、`lanDevice→clients_ipv4+clients_ipv6`。REST 未知模块和空模块列表报错；旧接口的过滤及回退行为保持不变。

终端可用 `--allow-ips`（IP 或 CIDR）、`--allow-macs` 筛选；同列表内满足任意项即可，两种列表均非空时须同时满足。对应环境变量为 `IKUAI_ALLOW_IPS`、`IKUAI_ALLOW_MACS`，列表用逗号分隔。新指标的 `--include-display-name` 和 `--include-comment` 默认关闭，避免终端名称/备注标签带来额外时序；名称及备注仍可能包含用户数据。`ikuai_clients_reported` 表示完整分页后的 API 总数，未扣除 allowlist 筛选。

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

当前内存字段按文档 KB 解释为 1024 bytes，仍需针对目标固件核对；新指标不输出未确认单位的 IPv4 终端瞬时速率，以及未确认累计语义的接口包数/丢包数。旧兼容速率按上表保留原值。终端接收速率面板通过累计字节的 `rate()` 展示。这些新语义仅影响显式启用的 REST 指标，不改旧指标的单位、类型或 CPU 索引。

### Prometheus、Dashboard 和回退

使用独立的 [Prometheus job 示例](examples/prometheus-v4.yaml)、[告警规则](examples/alerts-v4.yaml) 和 [Grafana v4 Dashboard](examples/grafana-dashboard-v4.json)。导入 Dashboard 后选择 Prometheus 数据源、job 和 instance；查询均限定 job/instance。终端和物理接口面板需要启用相应模块，默认采集时这些面板没有数据。旧 [Dashboard](examples/grafana-dashboard.json) 保持原样，可用于 Action 模式或开启兼容输出的 v4 模式；终端面板需启用相应模块。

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

<div align="center">

<img src="docs/img/logo.svg" alt="RosPanel" width="120" height="120">

# RosPanel Extended

**基于 Xray-core 的自托管 VPN 管理面板，适用于单台服务器和多节点网络。**

![Release](https://img.shields.io/github/v/release/WildSpy/rospanel-extended?sort=semver&color=2ea44f)
![Go](https://img.shields.io/github/go-mod/go-version/WildSpy/rospanel-extended)
![Linux](https://img.shields.io/badge/platform-Linux-555?logo=linux&logoColor=white)

[Русский](README.md) · **简体中文** · [العربية](README-AR.md) · [فارسی](README-FA.md)

[安装](#安装) · [从其他版本迁移](#从其他版本迁移) · [更新](#更新) · [节点](#节点) · [网络监控](#网络监控) · [路由](#路由与屏蔽) · [迁移主服务器](#迁移主服务器) · [功能](#功能) · [CLI](#cli) · [开发](#开发)

</div>

RosPanel Extended 将网页界面和 API 打包在同一个可执行文件中。主服务器使用 SQLite 保存数据，统一管理 [Xray-core](https://github.com/XTLS/Xray-core)、用户、订阅和套餐。用户需要另行安装 VPN 客户端。

面板可通过 ACME 自动申请 TLS 证书。部分证书颁发机构也支持 IP 地址。若计划迁移主服务器，请从一开始就使用域名，以便保留现有订阅链接。

## 安装

### Linux + systemd

在运行 systemd 的 Linux 服务器（amd64 或 arm64）上安装最新稳定版。按提示输入域名，或留空以使用 IP 地址。也可通过 `ROSPANEL_HOST` 预设域名。

```bash
curl -fsSL https://raw.githubusercontent.com/WildSpy/rospanel-extended/main/install.sh | sudo bash
```

如需手动安装，请执行以下命令。ARM64 用户请将 `amd64` 替换为 `arm64`。

```bash
curl -fsSL -o rospanel https://github.com/WildSpy/rospanel-extended/releases/latest/download/rospanel-linux-amd64
chmod +x rospanel
sudo ./rospanel install
sudo journalctl -u rospanel | grep -F -A6 'FIRST-RUN CREDENTIALS (shown'
```

首次安装后，打开日志中以 `/rospanel/` 结尾的地址。用户名和密码均为 `admin`。请立即修改密码，并在更改访问路径后保存完整地址。

### 防火墙

安装程序、面板和节点代理不会安装 UFW，也不会更改主机的默认策略。如果服务器已启用 UFW、iptables 或 firewalld，面板会自动放行自身协议所需的端口。

如需在全新服务器上配置 UFW，请在安装主服务器或节点时添加 `--setup-ufw`。

```bash
curl -fsSL https://raw.githubusercontent.com/WildSpy/rospanel-extended/main/install.sh | sudo bash -s -- --setup-ufw
```

安装程序会先放行检测到的 SSH 端口，再启用 UFW。如果主机已有规则，防火墙将保持不变。如果无法确定 SSH 端口，安装会在启用 UFW 之前中止。请事先确认可以使用服务商控制台。

- `ROSPANEL_FIREWALL=off` 即使带有该参数也禁止配置 UFW。
- 在服务环境中设置 `ROSPANEL_HOSTFW=off` 可停止自动放行端口，此时需自行放行。

此前的版本可能已自动启用 UFW。更新不会将其关闭，也不会删除旧规则，请用 `sudo ufw status numbered` 检查。

### Docker

```bash
docker run -d --name rospanel --restart unless-stopped \
  --network host \
  --cap-add NET_ADMIN \
  --device /dev/net/tun \
  -v rospanel-data:/data \
  ghcr.io/wildspy/rospanel-extended:latest
```

数据保存在 `rospanel-data` 卷中。使用 AmneziaWG 需要 `NET_ADMIN` 和 `/dev/net/tun`。通过 `docker logs rospanel` 查看首次登录地址。

### 从其他版本迁移

从 AppsGanin/rospanel 迁移时，先更新主服务器，再更新节点。各分支的版本号相互独立，请先用数据库副本验证兼容性。以下命令在主服务器上备份数据并安装本分支。

```bash
sudo rospanel backup /root/rospanel-before-fork.tar.gz
curl -fsSL https://raw.githubusercontent.com/WildSpy/rospanel-extended/main/install.sh | sudo bash
```

域名提示留空即可沿用原设置。已有数据库会保留登录凭据，安装程序会显示 `panel is ready`。检查 `rospanel status` 和 `journalctl -u rospanel -n 50`，确认迁移成功，再验证登录、用户和订阅。回退主服务器时请恢复迁移前的备份。

如果节点代理从其他仓库更新，在每个此类 systemd 节点上执行一次以下命令。Docker 节点请用本项目的镜像重新创建容器并保留原数据卷。

```bash
curl -fsSL https://raw.githubusercontent.com/WildSpy/rospanel-extended/main/install.sh | sudo bash -s -- --update-node
```

脚本校验 `SHA256SUMS`，保留旧程序并重启 `rospanel-node`。节点无需重新加入。如需恢复旧代理，请执行以下命令。

```bash
sudo mv -f /usr/local/bin/rospanel.prev /usr/local/bin/rospanel && sudo systemctl restart rospanel-node
```

## 更新

更新前先备份并阅读[发布说明](https://github.com/WildSpy/rospanel-extended/releases/latest)。先更新主服务器，再到**服务器**页面更新代理。若 GitHub 限流，代理会自动重试。更新后检查节点版本、连接和订阅。Docker 用户请拉取新镜像，使用原数据卷重建容器。

默认使用稳定版。可在常规设置中为主服务器和兼容代理启用 `dev` 预发布版。切回稳定版不会降级，只有版本号更高时才会更新。自动更新计划需单独设置。

## 节点

在**服务器 → 添加节点**中获取命令并在新服务器上运行，也可通过 SSH 安装。一次性令牌有效期为 24 小时。仅对可信主服务器使用 `--insecure`。节点主动连接主服务器获取配置和用户，客户端直接连接节点。用 `rospanel node status` 检查本地代理。如需经过多台服务器，可使用[多跳](#多跳)或 [CDN 级联](#cdn-级联)。

### 网络监控

- **服务器**页面显示连接质量。打开节点监控可查看历史曲线。
- **带宽**显示最近一分钟的平均收发速率。设置链路容量后，面板按两个方向中较高的速率计算使用率。
- **延迟**默认通过 ICMP 测量。若 ICMP 不可用，自动模式显示 TCP 建连时间。
- **丢包率**仅通过 ICMP 测量。破折号表示没有测量数据。主服务器卡片显示平均延迟和丢包率。
- **健康度**以 0 至 100 分表示服务器状态。
- 在网络监控设置中可选择测量方式和间隔、节点间探测及主服务器 ICMP 自动配置。关闭探测后仍会统计流量。

### 多跳

多跳让流量依次经过多台服务器：客户端 → 入口 → 中转 → 出口，中转服务器可以有多台，也可以没有。在**服务器 → 多跳**中创建路由，然后在**访问组**中授予访问权限：否则任何人都看不到该路由，未加入任何组的用户也不例外。授权后，它会作为单独的配置出现在订阅中。

路由流量遵循**入口**服务器的“路由”设置：

1. 首先应用屏蔽规则。
2. 通道中列出的地址走对应通道。例如，**直连**通道中的本地网站直接从入口服务器出站，即使该通道排在最后也有效。
3. 其余流量走链路。

中转和出口服务器对这些流量只应用屏蔽规则。在经由 R 的受保护路由中，所有未被屏蔽的流量都走链路。配置、IP 规则和诊断见[多跳指南](docs/MULTIHOP.md)（俄语）。

### CDN 级联

CDN 级联将入口节点的地址隐藏在 CDN 之后，并通过另一节点出站：客户端 → CDN → 入口节点 → 出口节点。客户端通过 XHTTP 连接 CDN 域名，双向数据均使用 GET 请求传输，因此也适用于不放行 POST 的 CDN。

需要两个已接入的节点，主服务器不能参与级联。入口节点须有自有域名、可信证书、443 端口上的 TLS，以及支持 XHTTP 的代理。

1. 打开**服务器 → CDN** 并创建级联：选择入口、出口、网桥和提供商，填写 CDN 域名。Beget CDN 和 Yandex CDN 提供预设参数，其他 CDN 请选择**自定义**并编辑 JSON。
2. 在 CDN 控制台中将源站设为入口节点域名的 443 端口，使用 HTTPS，SNI 填写同一域名。保持路径与级联一致，允许 GET，并对该路径关闭缓存。
3. 点击**检测 CDN**，确认请求能经 CDN 到达入口节点的 XHTTP。然后更新订阅，并通过隧道核对出口 IP。

- 节点间的**网桥**可选 Vision、REALITY 或 Hysteria2。使用 Vision 时，面板会自动配置出口节点，且不会向用户开放 VLESS。REALITY 和 Hysteria2 须事先在出口启用。
- 入口节点上未匹配明确规则的所有流量默认通过级联。每个入口节点仅允许一个级联。
- **出口故障时阻断流量**可防止出口不可用时流量从入口节点直接出站。
- **在订阅中隐藏直连 XHTTP** 后，用户只会看到经 CDN 的链接。
- 客户端须支持 XHTTP，sing-box 不支持。INCY 可能忽略 `extra` 参数，请添加订阅规则 `user_agent contains incy → xray-json`。
- 如需更换入口、出口或网桥，请重建级联。更改路径后，请更新 CDN 设置和订阅。

## 路由与屏蔽

每台服务器的**路由**选项卡用于设置屏蔽规则和通道：直连、WARP、Opera、代理池和级联。规则自上而下匹配，屏蔽规则优先，最后一个通道接收所有未匹配的流量。**检查域名**会显示服务器将普通连接发往何处，以及命中了哪条规则。该检查不包含多跳路由。

### 规则与自定义 Geo 数据库

规则支持域名、IP 和子网、`regexp:`、`geosite:` 与 `geoip:` 分类、`iplist:` 列表，以及附加数据库分类 `ext:文件.dat:分类`。可一次粘贴整个列表，包括来自 Xray 或 3X-UI 配置的列表。无法生效或 Xray 不接受的条目不会保存，面板会显示错误。

附加数据库与默认的 `geosite.dat` 和 `geoip.dat` 并存：

- 面板已内置 **runetfreedom 数据库** `geosite_RU.dat` 和 `geoip_RU.dat` 的来源，无需填写链接。
- 在主服务器设置的 **Geo** 选项卡中添加**自定义数据库**：填写文件名和 `.dat` 文件的 `https` 链接。第一个链接不可用时会使用下一个。然后在规则中引用分类，例如 `ext:mybase.dat:mylist`。
- 只有规则需要时，服务器才会下载数据库。节点无法访问来源时，会从主服务器获取副本。节点代理须为新版本。
- 新文件通过检查后才会安装，出错时保留原文件。数据库下载完成前，引用它的规则不生效。
- `geosite_RU.dat` 约占 100 MB 磁盘空间，`ru-blocked-all` 等大型分类在 Xray 启动时最多占用 200 MB 内存。小型服务器请留意。

### 屏蔽 BitTorrent

**路由**选项卡中的**屏蔽 BitTorrent** 对经由 Xray 和 AmneziaWG 的连接生效：

- 拦截未加密的 BitTorrent、公共 Tracker 和 DHT 网络。按内容识别流量，不封锁端口。
- 服务器会自行识别加密节点：短暂连接可疑地址，如果对方是 BT 客户端，就将该地址和端口屏蔽一小时。下载开头的部分数据可能仍会通过。
- 完整屏蔽需要 Linux、`nftables` 软件包和 `NET_ADMIN` 权限。缺少时仅 Xray 规则生效，AmneziaWG 流量不受检查。节点代理须为新版本。
- 每台服务器单独设置。使用多跳和级联时，入口服务器也要启用：从入口直接出站的流量不会到达出口。

## 迁移主服务器

迁移需要公共域名。先单独备份，再在管理页面打开主服务器迁移，填写目标地址并选择 DNS 更新方式。在新服务器运行面板生成的命令，配对令牌有效期为 15 分钟。

检查端口、证书和协议。手动管理 DNS 时，请在切换后更新 A 和 AAAA 记录。确认原域名下的订阅、客户端和节点正常，待 DNS 缓存过期后再停用旧服务器。新服务器写入数据后回切 DNS 可能导致数据丢失。详见[迁移和灾难恢复](docs/MIGRATION.md)。

## 功能

- **协议**包括 VLESS Vision、XHTTP、NaiveProxy、Mieru、Snell v5/v6、Hysteria2、AmneziaWG 和 Telegram 代理，支持自定义入站配置。
- **用户**支持分组、有效期、流量、速率和设备限制、IP 限制及 HWID 绑定。用户详情显示应用和协议活动。
- **订阅**可按套餐和应用定制，支持服务器筛选、令牌轮换、自定义页面和外部订阅导入（包括 Happ Subscription）。
- **自动选择**按组测试延迟。Clash 和 sing-box 直接从配置获取分组。Shadowrocket 用户添加订阅后，还需在 **Config** 中导入订阅页上的配置链接。

### 连接说明

自定义入站连接还支持 Trojan、Shadowsocks-2022、TURN-VK 和 WireGuard。面板内置了伪装网站（12 种模板）。

- NaiveProxy 和 Mieru 默认关闭。前者共用 VLESS 的 TLS 端口，需要可信证书，后者使用独立端口。
- Snell 为每位用户分配独立的 TCP 端口，以 UUID 为密钥。Shadowrocket 支持 `snell://`。Clash 配置中的 v5 需要 mihomo 1.19.26+，v6 需要 1.19.34+。
- Telegram 支持独立端口上的 MTProto fake TLS 和通过 TCP 443 上的 WebSocket 连接的 WEB 代理。后者需要自有域名和可信证书。仅启用 WEB 时不会开放 fake TLS 端口。链接位于订阅页。
- [VLESS → Tor](docs/TOR.md) 仅支持 TCP。如需始终使用 Tor，请选择仅含 Tor 的分组，混合组可能选择普通出口。

### 管理与集成

- 通过 WARP、Opera、代理池和[多跳链路](#多跳)进行[路由](#路由与屏蔽)，支持自定义 Geo 数据库，可屏蔽广告和 BitTorrent。
- 套餐、流量包、钱包、优惠码、推荐计划、YooMoney 和 Telegram Stars。
- 角色、TOTP、审计、滥用检测和备份。
- Telegram 机器人、Mini App、通知、[HTTP API](docs/api/zh.md)、[OpenAPI](docs/openapi.json)、Webhook、MCP、Prometheus 和 [Grafana](docs/grafana/README-zh.md)。
- 界面支持俄语、英语、中文、阿拉伯语和波斯语。

## CLI

- `rospanel install` — 安装并启动服务
- `rospanel uninstall [-y]` — 卸载服务并保留数据
- `rospanel backup [FILE]` — 创建备份
- `rospanel restore [-y] <FILE>` — 恢复备份
- `rospanel disaster-recover --from <FILE> [--passphrase <PASSWORD>]` — 灾难后恢复主服务器
- `rospanel node install --join '<URL>'` — 加入节点
- `rospanel node status` — 查看节点状态
- `rospanel node set-panel <URL>` — 更改主服务器地址
- `rospanel node uninstall [-y]` — 卸载节点服务

管理服务需要 root 权限。恢复备份后请重启服务。使用 `rospanel help` 查看参数。

## 开发

请使用 [go.mod](go.mod) 指定的 Go 版本、Node.js 24.22.1 和 npm。在仓库根目录先构建前端，Go 会将 `web/dist` 嵌入可执行文件。

```bash
npm --prefix web ci
npm --prefix web run typecheck
npm --prefix web run lint
npm --prefix web run build
go test ./...
```

发布开发版或稳定版前，请在干净的候选版本上执行[完整检查](scripts/release-preflight.sh)。将示例中的 5.22.0 换成本分支上一稳定版的镜像标签。Docker 需支持 Linux ARM64 和 AMD64，且能访问 `/dev/net/tun`。

```bash
BASELINE_VERSION=5.22.0
BASELINE_IMAGE="ghcr.io/wildspy/rospanel-extended:$BASELINE_VERSION" bash scripts/release-preflight.sh
```

脚本检查前端和 Go 代码，运行[集成测试](scripts/integration-lab.sh)（包括多跳，以及使用真实 BT 客户端的 BitTorrent 屏蔽测试），并在两种架构上验证全新安装和升级。参阅[更新日志](CHANGELOG.md)和[提交规范](.agents/rules/changelog-and-commits.md)。

## 免责声明

请在自己的服务器上合法使用本软件，遵守服务商规定并保护用户数据。软件不提供任何担保。

## 致谢

本项目基于 [AppsGanin/rospanel](https://github.com/AppsGanin/rospanel) 和 [Shu1t3/rospanel-shu1t3](https://github.com/Shu1t3/rospanel-shu1t3)。感谢 Xray-core 和其他开源项目的贡献者。

## 许可证

[GNU AGPL v3.0](LICENSE)

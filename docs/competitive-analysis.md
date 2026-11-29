# 同类项目分析

本文是 BoxFleet 持续维护的同类项目分析文档，覆盖代理面板、转发面板、二者兼有的管理平台，以及穿透、组网与防火墙控制面。用于比较配置模型、主从架构、节点负担、授权、出口策略和发布机制，为当前与后续设计提供依据。

最近更新：2026-10-22。GitHub 星数采集时间：**2026-10-22 01:16（Asia/Shanghai）**，数据来自 [GitHub 仓库 API](https://docs.github.com/en/rest/repos/repos#get-a-repository) 的 `stargazers_count`。星数是静态快照，各分类独立按主仓库星数降序排列；同星数按仓库名称排序。主控与节点星数分别记录，不相加。分类依据已核实的主要能力；仅有“链式代理”不自动归为兼有端口转发。

## 维护约定与证据

- 新增项目时记录准确仓库、核心、实际架构、配置扩展方式、借鉴点及限制；明确区分源码确认、官方文档说明和待核实候选。
- 更新星数时同步更新本文、采集时间和[仓库快照](references/competitive-analysis-manifest.json)，并重新排列各分类。快照保留源码核查版本；刷新星数不意味着重新审查了最新代码。
- GitHub 星数用于排序，不代表安全、成熟度或性能。最近推送也不等于持续维护承诺；公开仓库不一定开放核心源码。
- 能力结论尽量链接到固定提交的源码，官方文档补充使用方式；版本、许可证或维护状态改变时更新结论。
- 目前资料来自 GitHub CLI、REST API、官方文档及源码阅读，未运行外部安装脚本、构建项目、做实机性能或稳定性验证。

## 代理面板

| 项目 | GitHub 星数 | 核心与实际架构 | 高级配置方式 | 对 BoxFleet 的意义 / 限制 |
| --- | ---: | --- | --- | --- |
| [3X-UI](https://github.com/MHSanaei/3x-ui) | 48,371 | Xray；可单机，也支持主面板管理子 3X-UI | Xray 配置、出口、路由与原生 JSON 相关入口 | 多节点是 Master–Panel，子机仍运行完整面板；文档与 main UI 可能演进不同，编辑细节须按选定版本复核 |
| [SSPanel-UIM](https://github.com/Anankke/SSPanel-UIM) | 10,437 | 面板不固定核心，取决于配套节点后端 | 节点 custom_config 的 JSONEditor code/tree 模式 | custom_config 不是任意核心配置的保证，字段语义由后端决定 |
| [s-ui](https://github.com/alireza0/s-ui) | 10,106 | sing-box；本机面板、数据库与核心集成；源码有内嵌核心及协议管理 | 入站、出口、路由等结构化管理 | 适合研究协议表单；本次没有确认独立轻 Agent 主从架构 |
| [Hiddify Manager](https://github.com/hiddify/Hiddify-Manager) | 9,389 | Xray + Hiddify-core/sing-box；本机完整套件及父/子面板 | 模板覆盖、用户 Extra Params、服务端出口模板 | 模板复用很灵活，但引入 Jinja 上下文和较重节点组件；不是仅有薄 Agent |
| [Marzban](https://github.com/Gozargah/Marzban) | 7,469 | Xray；Panel 可运行本地核心并控制 Python Marzban-node | 原生 Xray JSON，再注入 DB 用户与统计配置 | 配置所有权边界清楚；本次检查是中央 startup config 传播到节点，不能直接视为每节点 Profile |
| [Remnawave](https://github.com/remnawave/panel) | 5,243 | Xray；Panel + 独立 Node；Node 为 TypeScript/NestJS，容器中 S6 管理核心 | 完整 Config Profile，节点选择 Profile 及其中启用的入站；Snippet 复用出口/路由数组 | 配置复用值得参考；不是 Go 薄 Agent；Panel 后端不在当前公共仓库 |
| [V2Board](https://github.com/v2board/v2board) | 5,058 | 主控 + 配套服务端；内核由后端决定 | 本次上游路由 action 为 block/dns | 社区后端能力不能全部记成上游面板功能 |
| [Xboard](https://github.com/cedar2025/Xboard) | 4,789 | 主控 + 节点后端；该后端支持 sing-box / Xray | 面板 custom_outbounds/custom_routes JSON；节点另有原生配置扩展 | 跨核心出口白名单不含 direct/freedom；不能推断面板支持任意直连源 IP 参数 |
| [Marzneshin](https://github.com/marzneshin/marzneshin) | 704 | Panel + Marznode；存在 Xray、sing-box、Hysteria2 三套适配器 | 按 node/backend 读写 JSON/YAML，gRPC 配置/重启接口 | 服务、节点、入站授权与后端解耦值得参考；主控/节点最近推送为 2025-10-04/03，约一年未更新 |
| [Nexora](https://github.com/Nexora-VPN/panel) | 239 | 官方称 Go 主控 + Vue 3，SQLite/PostgreSQL；mTLS 主控主动访问无数据库节点；厂商声明节点链接 sing-box 库 | 共享出口池、Template、表单与原生 JSON、节点局部覆盖、内置正向/反向隧道 | 官方文档确认，核心源码未公开；归代理面板并标注隧道能力，不等同通用端口转发；失联约三分钟停止服务 |
| [CELERITY](https://github.com/ClickDevTech/CELERITY-panel) | 218 | Node.js/MongoDB 主控；Go cc-agent + Xray，另有 Hysteria2 | Hysteria ACL、自定义出口、Xray chain/reverse topology | 有真实 Go Agent；主控主动调用 Agent HTTP API，部署仍有 SSH 工作，不是 outbound-only pull |
| [PPanel](https://github.com/perfect-panel/backend) | 147 | 官方节点基于 Xray 分支；主控 + ppanel-node | DNS/出口/阻断表单，全局继承与节点覆盖 | 本次表单只有 prefer_ipv4 / prefer_ipv6；没有找到固定源 v4/v6 绑定字段 |
| [妙妙屋 X](https://github.com/iluobei/miaomiaowuX) | 78 | 主控 + mmw-agent；外置 Xray 或 PRO 内嵌 Xray | 出口/规则界面、JSON 预览、完整配置编辑、历史回退 | UI 行为来自官方文档，未运行实例；统计和管理字段仍由系统注入或保留 |
| [X-Net](https://github.com/xpanel-cp/x-net) | 47 | 宣称 sing-box Panel/Agent | 宣称路由、DNS、多节点及 HMAC | 当前公开仓库只有文档/安装内容；LICENSE 标明 proprietary/confidential，核心不可审查或直接复用 |
| [ashvvvvv/mini-sb-agent](https://github.com/ashvvvvv/mini-sb-agent) | 43 | 基于定制 sing-box 的 Xboard 节点程序，按拓扑裁剪，按节点隔离出站 | 按节点配置入站和 direct / Shadowsocks 出站，兼容 Xboard 同步 | 面向小内存 NAT VPS；内存数字只是作者报告，本次未测；未识别明确许可证，不能据此承诺内存预算 |
| [buerka/Sbmgr](https://github.com/buerka/Sbmgr) | 2 | Go + 内嵌管理 UI + 独立 sing-box，有用户/设备/组策略及主从管理文档 | 用户分组策略、个人覆盖、设备和多机线路管理 | 可研究个人覆盖与多机线路；主从细节本次主要核实到文档/代码结构；GPL-3.0-only |
| [hann0w0/SingBox-Panel](https://github.com/hann0w0/SingBox-Panel) | 1 | Go Panel/Agent；Agent 主动 WSS 反连，独立官方 sing-box；托管模式与完整原始 JSON 模式 | 面板托管配置与完整原始 JSON 两种模式 | 形态很接近 BoxFleet；实际 apply 代码有 check、备份、原子替换、服务运行证据与失败回退；未识别明确许可证 |
| [Sen62455/PolyFleet](https://github.com/Sen62455/PolyFleet) | 1 | Go 主控 + outbound-only HTTPS Agent，typed Hysteria2/固定 sing-box Reality profile | 结构化协议配置和固定模板；明确限制任意 JSON | 可研究 ACK、batch/sequence 幂等、desired/pending/applied/failed；Agent 自带 SQLite，违反 BoxFleet 节点约束，不能照搬；Apache-2.0 |
| [Jackyderrick/singbox-chain-panel](https://github.com/Jackyderrick/singbox-chain-panel) | 0 | Python 单文件本机面板，客户/设备绑定 SOCKS5 出口 | 客户/设备与 SOCKS5 出口绑定，修改本机既有配置 | 产品模型直观；main 是单机，分布式只在设计分支；使用 Clash API 统计不能直接替代 BoxFleet 的计费；未识别明确许可证 |
| [kosje/skysbx-node](https://github.com/kosje/skysbx-node) | 0 | 反向 WS，内嵌 sing-box，config/users 分通道；配置失败恢复旧配置，单独热更新用户 | 完整配置下发与用户热更新分离，失败恢复旧配置 | 可研究 desired/applied 与实际运行入站反馈；依赖嵌入核心/定制适配，不适合直接替换 BoxFleet 的独立服务；GPL-3.0 |
| [xuthus5/boxd](https://github.com/xuthus5/boxd) | 0 | sing-box 本机控制面，原生 JSON 页面、表单、dry-run、差异、引用拓扑诊断 | 结构化表单、原生 JSON、预校验与配置差异 | 最适合研究高级编辑器；README 明确 PoC；Apache-2.0 |

## 转发面板

| 项目 | GitHub 星数 | 数据面 / 架构 | 值得借鉴 | 已确认限制 |
| --- | ---: | --- | --- | --- |
| [realm-xwPF](https://github.com/zywe03/realm-xwPF) | 1,267 | Realm + Bash TUI/辅助脚本，本机管理 | 源 IP 指定、权重/iphash、配置导入、MPTCP | 故障转移来自额外探测脚本，不能说是原生 Realm 能力 |
| [Flux 上游](https://github.com/bqlpfy/flux-panel) | 977 | Spring Boot + React + 定制 GOST 节点 | 隧道配额、限速、单/双向计费 | README 明确暂停维护，恢复时间不确定 |
| [ForwardX](https://github.com/poouo/Forwardx) | 367 | Express/tRPC 主控 + Go Agent；iptables/nftables/Realm/socat/GOST/Nginx/自有隧道 | 独立链路资源、固定多跳、入口/出口组、能力矩阵、套餐与对账 | 主备出站只支持 TCP + GOST 普通转发/GOST 隧道；目标选择不等于源 IP 绑定 |
| [Sagit-chu/flvx](https://github.com/Sagit-chu/flvx) | 294 | Flux 衍生，Go 重写后端 + 定制 GOST | 节点/用户/隧道分组、批量操作和资源分享 | 独立项目，需按自己的版本与许可分析。 |
| [RelayPanel](https://github.com/MoeShinX/relay-panel) | 216 | Rust Axum 主控 + Tokio relay-node；WS 推送和 HTTP fallback | 熔断、DNS 刷新、多目标、升级、流量倍率和套餐 | 不是任意代理内核编辑器；源绑定当前仅节点级 IPv4 |
| [Zelay](https://github.com/enp6/Zelay) | 175 | 宣称 Realm Agent / NAT 单端口复用 | 产品和交互参考 | README 明确暂无开源计划，核心实现不可审查 |
| [nft-forward](https://github.com/xjetry/nft-forward) | 124 | Go nft-server/nft-agent；主控 SQLite，节点无 DB/Web；反向 WS | 组合节点展开、多跳端口协调；内核 DNAT 与 userspace split-TCP 可逐跳选择 | 不是所有协议都能使用同一转发模式；未识别明确许可证 |
| [0xUnixIO/relay](https://github.com/0xUnixIO/relay) | 41 | Rust 自实现 TCP/UDP；Master + 轻 Node；gRPC mTLS 双向流；数据库在主控 | 分层多跳、健康隔离、轮询/随机/延迟/主备策略、端口分配 | 每层最多 8 节点，整链不允许节点重复，是 layered DAG |
| [code-gopher/gostPanel](https://github.com/code-gopher/gostPanel) | 41 | Go，多 GOST 节点、隧道/转发，有部署脚本和前端 | 资源 UI 候选 | 主要核实到结构和官方说明，通信与热更新未深审 |
| [nekopass](https://github.com/hajidishu/nekopass) | 41 | Go Panel/Agent，自实现转发与隧道 | TCP/UDP、TLS/SNI 复用、H2、NAT 端口复用、入口出口权限 | 本次阅读结构与相关实现，未实机测试协议和计费准确性 |
| [iptables-web-panel](https://github.com/wcfbxw/iptables-web-panel) | 24 | 稳定版 Python/iptables；实验版涉及 Rust/nftables；本机面板 | 最小 DNAT 模型、按端口限额/到期、域名更新 | 无中央 Agent；要求 IPv4；未识别明确许可证 |
| [NorwayXZ/flux-panel](https://github.com/NorwayXZ/flux-panel) | 6 | Spring Boot + React + 定制 GOST 节点 | 入口容灾、多级隧道、内网接入、按实际关系生成只读拓扑图 | 独立维护分支，不能算作 Flux 上游功能。 |
| [jaycen-0502/realm-panel](https://github.com/jaycen-0502/realm-panel) | 1 | Go + Realm + Agent，JSON 文件持久化 | 原子落盘、重启失败恢复、nft 计数与 Realm 分离 | Agent 注册后由主控访问节点 6800 端口，不是反向拉取 |
| [kukumi1/flux-panel-plus](https://github.com/kukumi1/flux-panel-plus) | 0 | Go + MySQL，基于 Flux 衍生分支 | 文档列多跳端口协调、审计、HA/DDNS、Xray 管理 | 主要核实到文档/目录；暂按转发面板归类，代理管理能力待深入核实。 |
| [rrr-agnar/realm-panel](https://github.com/rrr-agnar/realm-panel) | 0 | FastAPI/SQLite/paramiko，SSH 零 Agent | 端口占用、漂移对账、只按入口计费 | nftables 模式只发现/对账而非面板 CRUD；作者定位自用，未提供完整多租户隔离 |
| [starlgz/gost-panel](https://github.com/starlgz/gost-panel) | 0 | FastAPI + Vue，本机 GOST v3 | services/chains 对象 API 同步并写回文件 | 没有确认独立 Master–Agent；不能据静态阅读承诺任何编辑都不断流 |

## 代理与转发兼有

| 项目 | GitHub 星数 | 核心与实际架构 | 配置方式 | 对 BoxFleet 的意义 / 限制 |
| --- | ---: | --- | --- | --- |
| [Captain / bosun](https://github.com/zeptop-dev/captain) | 5 | Go 中央面板 + root Agent，独立运行 sing-box/Xray/mita/Hysteria 等核心；有 realm/nft/tcp/udp/hops 转发 | 出口表单与原生 JSON、代理链、默认出口、有序规则 | 优先读：共享 spec、出口/路由、原生 override、能力校验及配置状态；MIT |
| [cuijianzhuang/Polaris](https://github.com/cuijianzhuang/Polaris) | 1 | 主控/Agent 源码，宣称多核心、gRPC/mTLS、realm/GOST，另有私有 pro 模块 | 宣称节点/全局路由、链式出口和回滚；待逐项核实 | 发现候选；未逐项验证，也未识别明确许可证 |

## 穿透、组网与防火墙控制面

这类项目提供底层网络或运维控制能力，与代理面板的用户授权、订阅和出口策略并不等价；运行时和部署工具也会明确标注。

| 项目 | GitHub 星数 | 数据面 / 控制面 | 借鉴点 | 与 BoxFleet 的差别 |
| --- | ---: | --- | --- | --- |
| [NetBird](https://github.com/netbirdio/netbird) | 30,126 | WireGuard；Management、Signal、Relay、Agent，组件可以组合部署 | Overlay 地址分配、ACL、路由、NAT 穿透及 relay 设计 | 解决完整私网组网，复杂度显著更高；许可按目录区分 |
| [EasyTier](https://github.com/EasyTier/EasyTier) | 14,199 | P2P Overlay 运行时及相关管理能力 | 组网和路径选择参考 | 不应将 Overlay 能力等同于多租户代理授权或出口策略 |
| [frp-panel](https://github.com/VaalaCat/frp-panel) | 1,858 | Master/Server/Client，FRP；WireGuard 组网为实验性能力 | 穿透资源编排、配置管理、角色分离 | 不是通用 sing-box 出口控制面；不能把 WG beta 当成熟底座 |
| [ix-transit-fabric](https://github.com/ike-sh/ix-transit-fabric) | 14 | EasyTier + nftables，双机 Shell 部署工具 | 私网组网与内核转发组合 | 不是 Master–Agent 面板；文档明确不自动切线 |
| [Nettica client](https://github.com/nettica-com/nettica-client) | 5 | WireGuard 节点 Agent | 客户端调和和节点网络配置参考；MIT | 本次仅调查客户端，不推断整个控制面都开源或同许可 |
| [HopDeck](https://github.com/hopdeck/hopdeck) | 0 | SSH 管理，无节点 Agent，nftables | 结构化规则 + 文本；变更预览、漂移检测、host-side 自动回退 | 更适合作为防火墙发布设计参考，不用于代替我们的 Agent |

## 配套节点与后端仓库

主表按主仓库排序；下表独立记录配套仓库的星数，避免把组件热度合并为项目热度。

| 仓库 | GitHub 星数 | 与主项目的关系 |
| --- | ---: | --- |
| [Xboard-Node](https://github.com/cedar2025/Xboard-Node) | 356 | sing-box/Xray 双核心后端 |
| [Marzban-node](https://github.com/Gozargah/Marzban-node) | 322 | Python 节点；RPyC/REST |
| [Remnawave Node](https://github.com/remnawave/node) | 190 | 独立节点；Xray 运行与进程管理 |
| [Marznode](https://github.com/marzneshin/marznode) | 78 | 多后端节点 |
| [nexora-migrate](https://github.com/Nexora-VPN/nexora-migrate) | 57 | 独立 Go 迁移工具，公开适配器与转换源码；GPL-3.0，不能代表 Panel/Node 核心开放 |
| [PPanel Node](https://github.com/perfect-panel/ppanel-node) | 32 | Xray 分支节点 |
| [Nexora Node](https://github.com/Nexora-VPN/node) | 4 | 数据面发行与文档仓库；核心源码未公开，不能按开源节点实现归类 |
| [bosun](https://github.com/zeptop-dev/bosun) | 3 | Captain 配套 Agent，也可独立运行本机面板 |

## 待深入核实的候选

以下来自关键词扩展搜索；未完成能力、许可和安全性核查，不参与已确认能力的比较。

| 项目 | GitHub 星数 | 初步方向 |
| --- | ---: | --- |
| [anywherelan/awl](https://github.com/anywherelan/awl) | 706 | Overlay 组网；仅发现，待核实。 |
| [pairmesh/pairmesh](https://github.com/pairmesh/pairmesh) | 174 | Mesh 组网；仅发现，待核实。 |
| [yhl452493373/frps-panel](https://github.com/yhl452493373/frps-panel) | 129 | FRP 服务端面板；仅发现，待核实。 |
| [yhl452493373/frpc-panel](https://github.com/yhl452493373/frpc-panel) | 55 | FRP 客户端面板；仅发现，待核实。 |
| [xxl6097/go-frp-panel](https://github.com/xxl6097/go-frp-panel) | 24 | FRP 管理；仅发现，待核实。 |
| [aleaz/wgpl](https://github.com/aleaz/wgpl) | 1 | WireGuard 控制面；仅发现，待核实。 |
| [peerblade/PeerBlade](https://github.com/peerblade/PeerBlade) | 0 | WireGuard / 组网管理；仅发现，待核实。 |
| [vanhecke/naaf](https://github.com/vanhecke/naaf) | 0 | 网络配置状态管理；仅发现，待核实。 |

## 关键实现与证据

### 代理面板

- Remnawave：[Profile / Snippet](https://github.com/remnawave/panel/blob/79a7542f5929734a67b8bfb5c381261aff0d9584/docs/learn-en/config-profiles.md)、[Node 的 S6 进程管理](https://github.com/remnawave/node/blob/ea7a835485af81ec464ebbf7acaaa7d6dd486a05/src/modules/xray-core/xray-process.service.ts)。Profile 是原生核心配置，Snippet 是可复用片段，不能等同于无限无冲突合并。
- Marzban：[核心配置 API](https://github.com/Gozargah/Marzban/blob/7f396db3e703d71a28060bc9ce4a532ec64cb1f4/app/routers/core.py)、[用户和统计注入](https://github.com/Gozargah/Marzban/blob/7f396db3e703d71a28060bc9ce4a532ec64cb1f4/app/xray/config.py)、[Node RPyC/REST 与证书](https://github.com/Gozargah/Marzban-node/blob/607cb4d2c94019219ab91a8df5eeed1ff49b1ecf/main.py)。
- Marzneshin：[node/backend 配置 API](https://github.com/marzneshin/marzneshin/blob/d3b25e23c4977c63eacc6aca591e0cdf0c2bcd68/app/routes/node.py)、[Marznode gRPC 契约](https://github.com/marzneshin/marznode/blob/7cbf426bd0e6af47b452508d24862e3f99faae27/marznode/service/service.proto)。
- s-ui：[核心实现](https://github.com/alireza0/s-ui/blob/21866906a0ba260a829366ad56881b6b58d199af/core/box.go)。它与 BoxFleet 运行独立 sing-box 服务的方式不同。
- 3X-UI：[多节点官方说明](https://docs.sanaei.dev/docs/operations/multi-node/)。子节点是另一个面板，通过 API Token 或 mTLS 管理。
- Hiddify：[模板覆盖示例](https://github.com/hiddify/Hiddify-Manager/blob/027865407f02c0e914bc5fc330bc97bd1c07ccd6/docs/help_customize_proxies.md)、[父子面板说明](https://github.com/hiddify/Hiddify-Manager/blob/dev/docs/main_changes.md)。示例明确区分服务端 `xray/server/base/outbounds` 与 `hiddify-core/server/base/outbounds`；不能把客户端订阅模板误认为服务端出口。
- CELERITY：[Agent HTTP API](https://github.com/ClickDevTech/CELERITY-panel/blob/be2b65f3be1d00229299de0250bfefa6ba03fef9/cc-agent/api.go)。
- X-Net：[许可文件](https://github.com/xpanel-cp/x-net/blob/1e83833cdaec2e74b308b2f4a13beed6767ed0be/LICENSE)。
- Xboard-Node：[出口扩展边界](https://github.com/cedar2025/Xboard-Node/blob/0a29338e1f102a462363ce3527417029f89bab28/docs-custom-outbounds.md)。

### Nexora：适合作为配置产品参考，核心实现不可审查

2026-10-22 核查：官网的 GitHub 入口指向 `Nexora-VPN/panel`，不是其他同名桌面客户端。Panel、Node 的 README 均明确源码未公开；仓库主要发布二进制、安装与部署资料。本节能力依据官方文档，未运行实例，也没有审查其核心实现。

**分类与核心。** 暂归“代理面板”，附带节点间隧道能力。官方 [Template 文档](https://github.com/Nexora-VPN/nexora-vpn.github.io/blob/415655fd99bfac48b4a692aa81f0b66503ce8279/src/use/templates.md) 描述共享的入站、出口、Endpoint、规则集对象池，由模板选择并关联节点和用户；Advanced JSON 补充表单未覆盖的顶层配置。这里的 Endpoint 指 WireGuard 等接口，与 BoxFleet 的 Proxy + Host 不是同一业务概念。

**出口与规则。** [出口](https://github.com/Nexora-VPN/nexora-vpn.github.io/blob/415655fd99bfac48b4a692aa81f0b66503ce8279/src/use/outbounds.md) 可被多个模板复用，支持 detour、selector/urltest、默认出口以及单节点额外出口；文档描述删除前检查引用。[路由](https://github.com/Nexora-VPN/nexora-vpn.github.io/blob/415655fd99bfac48b4a692aa81f0b66503ce8279/src/use/routing.md) 同时提供表单和完整 JSON，可匹配 auth user、入站、目标、地址族等，并允许节点替换模板路由。上述目标地址族匹配不证明它提供固定本机 IPv4/IPv6 源地址绑定表单，本次未确认后者。

**主从与失联。** [Node 说明](https://github.com/Nexora-VPN/node/blob/75c065cc3c0fc13a11dd92fbdec70a433c622a3c/README.md) 描述主控通过 mTLS 主动访问节点，默认控制端口 62050；节点没有数据库。按[生命周期文档](https://docs.nexora-panel.org/how/node-lifecycle)，重启后等待重新下发，失联约三分钟停止服务。这与 BoxFleet 主动拉取并保留有效配置的模式不同；NAT 数据隧道不能自动解决节点管理端口的可达性。

**同步与隧道。** [同步文档](https://github.com/Nexora-VPN/nexora-vpn.github.io/blob/415655fd99bfac48b4a692aa81f0b66503ce8279/src/how/config-sync.md) 描述逐对象 hash、入站与用户集分开比较、差量更新、失败对账；属于文档声明，未验证不断流或回退保证。[隧道文档](https://github.com/Nexora-VPN/nexora-vpn.github.io/blob/415655fd99bfac48b4a692aa81f0b66503ce8279/src/use/tunnels.md) 描述 relay/origin、正向或反向拨号及多 profile 分担/备用；本次没有确认独立的任意目标 TCP/UDP 端口映射资源模型，因此不因存在隧道就移入“代理与转发兼有”。

**开放范围。** [Panel LICENSE](https://github.com/Nexora-VPN/panel/blob/4ace4ebf52c17e5977b04048c1c74d4b7e6d8e11/LICENSE) 是专有许可，同时称 Node 链接 sing-box 并按 GPL-3.0 分发；但当前 Node 公共仓库没有核心源码或独立 LICENSE，不能据该声明认为已取得可审查、复用的节点代码。[nexora-migrate](https://github.com/Nexora-VPN/nexora-migrate/tree/1b76f0230c376017108af1c2acafebfcc01e1b74/internal) 则有公开 Go 源码和 GPL-3.0 许可，本次读到 3X-UI 数据读取及配置转换入口，可另作迁移模型参考。文档站的文本/图片为 CC BY 4.0、站点代码为 MIT，与核心软件许可分开。

**对 BoxFleet 的意义。** 优先参考共享对象池、模板选择、节点覆盖与引用检查，以及“预期配置 / 实际运行对象”对账。不能直接照搬其 Node 接口扩展或热更新机制；也不应随之引入强依赖主控在线的失联策略。它是高相关的产品与架构观察对象，暂不是核心代码复用候选。

### 出口配置、编辑器与节点同步

- Captain：[出口、路由 UI](https://github.com/zeptop-dev/captain/blob/89ae8be1d117fed8cb32d6bdb333c05b13d0d5ed/web/admin/src/components/RoutingCard.tsx)、[存储与 spec 校验](https://github.com/zeptop-dev/captain/blob/89ae8be1d117fed8cb32d6bdb333c05b13d0d5ed/internal/store/egress.go)、[节点和公网地址发现](https://github.com/zeptop-dev/captain/blob/89ae8be1d117fed8cb32d6bdb333c05b13d0d5ed/docs/NODES.md)。其出口跟随入口地址的机制与 BoxFleet 需要的入站/出口独立绑定并不等价。
- bosun：[共享对象及禁止 override 的字段](https://github.com/zeptop-dev/bosun/blob/0fcca2c7949fdd9b4b620f63d800f7bb82d9a0aa/pkg/spec/spec.go)、[合并实现](https://github.com/zeptop-dev/bosun/blob/0fcca2c7949fdd9b4b620f63d800f7bb82d9a0aa/internal/core/override.go)。对象递归合并、数组/标量替换、null 删除；sing-box override 禁止 log/experimental/inbounds。它说明必须规定配置所有权，但此黑名单并不自动证明任意路由覆盖均安全。
- SingBox-Panel：[配置应用与回滚](https://github.com/hann0w0/SingBox-Panel/blob/a9088762ed9e78065684498042c8c55ba2e72b48/internal/services/agent/applyconfig.go)。
- boxd：[原生配置页面](https://github.com/xuthus5/boxd/blob/9fa41ed9cb8dfeb3c94f2cf1de1073a984117ad3/ui/src/features/advanced/raw-config-page.tsx)、[引用诊断](https://github.com/xuthus5/boxd/blob/9fa41ed9cb8dfeb3c94f2cf1de1073a984117ad3/internal/core/config_diagnostics_references.go)。
- skysbx：[配置切换和恢复](https://github.com/kosje/skysbx-node/blob/7e9388fb82a1c2bd5f59e6df9962d642c887434d/internal/engine/engine.go)。
- PolyFleet：[服务端流量去重](https://github.com/Sen62455/PolyFleet/blob/eace7225c68e50a2afac38750d1e64cd65d0b593/internal/store/traffic.go)、[Agent SQLite](https://github.com/Sen62455/PolyFleet/blob/eace7225c68e50a2afac38750d1e64cd65d0b593/internal/agent/local_store.go)。

### 转发模型与运行时

- ForwardX：[主备能力限制](https://github.com/poouo/Forwardx/blob/8a3e70ccd62fbfee301f3b919120d51e9892de28/server/routers/rules.crud.ts)、[规则模型](https://github.com/poouo/Forwardx/blob/8a3e70ccd62fbfee301f3b919120d51e9892de28/docs/guide/rules.md)。
- relay：[层结构校验](https://github.com/0xUnixIO/relay/blob/f7bd01b1ce9ca8e6e5ae70314bc781f73cb61bb9/crates/master/src/http.rs)、[节点选择和转发](https://github.com/0xUnixIO/relay/blob/f7bd01b1ce9ca8e6e5ae70314bc781f73cb61bb9/crates/node/src/forward.rs)。
- RelayPanel：[本机源 IPv4/接口选择](https://github.com/MoeShinX/relay-panel/blob/def56a5efa34387b80b077f468263667d6f1511f/crates/node/src/forwarder/outbound.rs)。`OUTBOUND_BIND_IPV4` 优先，再解析 `OUTBOUND_INTERFACE`，否则系统选择；非本机地址失败。
- nft-forward：[服务端、daemon、forward、nft、wsproto](https://github.com/xjetry/nft-forward/tree/5c099fdd6000dbfb088387c8494fbbbfb1de5025/internal)。
- Realm Agent：[HMAC、计数、应用与回滚](https://github.com/jaycen-0502/realm-panel/blob/e7bd3985f3f27c30ac4105f3d321139976e15126/agent.go)。
- GOST 本机面板：[apply_to_gost](https://github.com/starlgz/gost-panel/blob/7c884821e0f204ef95a281deaaa4ecb3671df34d/panel.py)。

### 穿透、组网与防火墙

官方与源码依据：[frp-panel WG 对象与 beta 限制](https://github.com/VaalaCat/frp-panel/blob/1a58b856d7de19de8669b7072872986d2fa1604a/docs/en/wireguard.md)、[确定性路由规划](https://github.com/VaalaCat/frp-panel/blob/1a58b856d7de19de8669b7072872986d2fa1604a/services/wg/routing_planner.go)、[NetBird 控制/数据面](https://docs.netbird.io/about-netbird/how-netbird-works)、[routing peer 与 HA](https://docs.netbird.io/manage/networks/how-routing-peers-work)、[ix-transit-fabric 的明确范围](https://github.com/ike-sh/ix-transit-fabric/blob/e56c6f853abb3ec15df67014f4b0825806ad3f2a/README.md)。NetBird 的 HA 不是负载均衡；出口切换也不能保证已有 TCP 连接延续。

HopDeck 已核对 [deploy.ts](https://github.com/hopdeck/hopdeck/blob/78e543af7fafcc9bb7351ee7becdb9a7507b2d1c/packages/server/src/firewall/deploy.ts)：先校验应用和回退脚本，检查漂移，启动脱离 SSH 的 60 秒 watchdog，再提交 nft 事务；以新 SSH 连接验证，失败立即回退，未确认由主机超时回退。仅管理自己拥有的 tables。它避免将“SSH 命令执行成功”当作“配置上线后仍可达”。

## 许可和维护状态


本节只记录当前仓库文件/API 结果，非法律意见。没有明确许可证不能默认允许复制；主控和节点许可也必须分别核查。

| 项目 | 本次识别结果 |
| --- | --- |
| Captain / bosun、CELERITY、realm-xwPF、ix-transit-fabric、Nettica client | MIT |
| boxd、PolyFleet、RelayPanel | Apache-2.0；RelayPanel 搜索缓存仍可能显示旧 AGPL，以当前 LICENSE 为准 |
| ForwardX、relay、frp-panel、Remnawave Panel/Node、Marzban Panel/Node、Marzneshin 主控、HopDeck | AGPL 系列；具体版本与例外看对应文件 |
| s-ui、Hiddify Manager、skysbx-node、Sbmgr | GPL 系列；组件、分支和例外须分别核查 |
| EasyTier | LGPL-3.0 |
| NetBird | 按目录：client 等 BSD-3-Clause；management/signal/relay/combined 等 AGPL-3.0，不能整仓写成 BSD |
| X-Net、Zelay | 核心不开放；不能作为可直接复用源码 |
| Nexora Panel / Node / migrate | Panel 专有；Node 未公开核心源码，Panel 对其 GPL-3.0 的声明不等于已取得可复用代码；独立 migrate 工具有源码及 GPL-3.0 许可 |
| nft-forward、SingBox-Panel、mini-sb-agent、singbox-chain-panel、Polaris、iptables-web-panel、Marznode | 本次未识别明确许可；复用前单独核查 |

维护上的具体信号：Flux 上游明确暂停；Marzneshin/Marznode 最近推送在 2025-10；Marzban-node 最近推送在 2025-03，但主控仍有近期活动，不能仅因节点更新少断言停止。新小项目即便最近频繁提交，也尚缺本次的升级、长稳和故障演练验证。机器可读快照见旁边的 `references/competitive-analysis-manifest.json`。


## 对 BoxFleet 的设计推论


以下是我们的判断，不是对外部项目功能的转述：

1. **先建立出口、规则、配置片段的对象边界。** 出口解决本机源 IP、上游代理和链式拨号；规则解决作用范围、匹配、动作和顺序；片段解决复用。不要把所有能力都塞进 User 或 Node 的固定列。
2. **常用表单 + 对象原生 JSON，再提供受约束的节点扩展。** Captain/bosun、boxd 和 Profile/Snippet 提供不同范例。表单应保留未知字段；完整配置模式需要明确由谁拥有用户鉴权和统计，不能默默覆盖 BoxFleet 生成结果。
3. **配置所有权比通用 deep-merge 更重要。** 数组替换、按 tag 合并和规则追加是不同语义。路由顺序、保留 tag、入站、鉴权、统计/可选 telemetry 的权限必须明确；预览应展示真实最终结果及来源。
4. **保存业务意图，按节点能力编译和校验。** ForwardX 的限制说明统一 UI 不能承诺所有后端都支持全部组合。BoxFleet 当前仍先支持固定 sing-box 版本，不因调研立即引入多核心。
5. **把代理路由与 L4 转发、Overlay 分开建模。** DNAT 的地址、计数、源地址保留和故障切换语义与代理出口不同；Overlay 只是可选传输底座。后续有转发需求再研究 relay/nft-forward，而不挤进本轮 IP 绑定。
6. **延续节点轻量和无数据库约束。** 优先参考独立核心与无节点 DB 的实现；内嵌核心、子面板、SQLite outbox 都只能选择性借鉴。本文没有验证任何项目的 RSS 数字。
7. **出口观测、本机可绑定地址、入口可达性分别呈现。** NAT 公网回显不证明本机拥有该地址，也不证明任意端口可达；入站与出站可以绑定不同地址。自动跟随和故障切换需额外定义触发、确认和回退语义。

第二阶段建议深入阅读顺序：Captain/bosun 的出口契约与 UI → boxd 的原生编辑/诊断 → Remnawave 的复用模型 → RelayPanel 的源地址校验。多跳转发单列后续研究：relay → nft-forward → ForwardX。先完成当前出口策略，不将支付、套餐、Overlay 或多核心一并引入。


## 检索方法

使用 `gh search repos` 和网络搜索，结合名称、描述、README、活跃时间和星数扩展。保留中英文及拼写变体，避免精确短语漏检。已使用的关键词包括：

```text
sing-box panel
singbox panel
sing-box panel in:description
sing-box panel in:readme
singbox in:name
xray panel in:description
xray panel agent in:readme stars:<100
hysteria panel node in:readme stars:<100
proxy-panel master agent in:readme stars:<100
port forwarding panel
转发 面板
realm panel
gost panel
nftables forwarding
relay tunnel panel
frp panel
wireguard control plane
mesh vpn
nftables panel
```

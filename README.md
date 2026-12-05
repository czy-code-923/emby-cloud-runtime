**当前更新 v0.20.34（Go 1.26.11及加密依赖更新）；2026-12-04 运维补充：独立媒体管家 v0.14.0 的求片等待分派、PT计费保护和Cookie/TV配对通过受限接口接入。主机加固工具采用新SSH会话确认、五分钟自动回滚和实际防火墙封禁验证。详见[主机加固与维护](docs/主机加固与维护.md)及[当前双后台操作手册](https://github.com/czy-code-923/emby-cloud-plan/blob/main/docs/当前部署与操作手册.md)。**

新增[求片权限与本地入库对账说明](docs/求片权限与本地入库对账.md)：限制新求片权限，手动等待请求可按已入库证据自动同步，保留原有执行和鉴权边界。

# 见微 Emby · Emby Cloud Runtime

**v0.20.29：白名单包含首次开通资格，已有账号直接叠加观影权益；修复兑换链接拦截、跨身份时长混加与到期续期兼容。普通影视、白名单和独立分区分别计时，权益边界见[规则说明](docs/白名单与多身份权益规则.md)。**

**v0.20.5：Bot 推广轮播支持5–3600秒，Telegram限流自动退避并保留置顶消息；手动选择至少停留15秒。多条独立跳转、紧凑Mini App推广卡及既有业务功能保留。**

**v0.18.0：新增媒体管家内网与 Mini App 管理入口，补齐播放容量资料和受权限约束的图片兼容；保留 v0.17.5 邮件、权限与商店行为。**

**v0.17.4：设备释放后可用正确密码在同一客户端重新登录，按当前设备配额重新登记；Bot和Mini App提示同步修正。**

**v0.17.1：修复普通用户原生媒体库授权，多线路共用同一用户进度与收藏；统一现金／积分商品目录，集中管理身份卡码，优化设备停用、用户搜索及Mini App排版。**

本轮配置与验证见 [身份商品、积分套餐与播放回传](docs/v0.16-身份商品与播放回传.md)。网盘解析与追新系统另行建设，新域名证书由管理员按需申请发布。

配置及验收范围见 [定时任务与群频道巡检](docs/v0.15-定时任务与群频道巡检.md)。原有身份、线路、商品、收款、证书和定时配置保留。

身份方案、配置步骤和边界见 [多身份与观影权限](docs/v0.14-多身份与观影权限.md)。已有普通账号、线路、证书和商店设置保留。

配置与权限边界见 [永久白名单与线路媒体库](docs/v0.13-永久白名单与线路媒体库.md)。已有商品、账号和证书不自动改写。

注册席位统计与显示范围见 [Emby 账户与注册席位](docs/v0.12-Emby账户与注册席位.md)。

观影数据与统计边界见 [可信观影摘要与签到显示](docs/v0.11-可信观影摘要与签到显示.md)。保号窗口、原复制按钮、现有商品与权限保持原规则。

本次修订见 [机器人复制布局修正](docs/v0.10.1-机器人复制布局修正.md)。保留 v0.10.0 的分区商店、管理员核款、白名单和现有业务功能。

当前程序提供独立管理后台、Emby、OpenStrm、PostgreSQL、入口隔离、加密备份和发布升级。依据 [emby-cloud-plan v8.1](https://github.com/czy-code-923/emby-cloud-plan) 持续开发；会员 A/B 保号、人工核款发卡、共享钱包冻结、事故保护/补偿、来源权益退款和24模块配置总控已集成。新增功能见 [分区商店与机器人核款](docs/v0.10-分区商店与机器人核款.md)、[分区服务与权限](docs/v0.9-分区服务与权限验收.md) 和 [窗口保号与会员商店](docs/v0.8-窗口保号与会员商店.md)，当前范围与验证边界见 [v0.10.0逐项验收](docs/acceptance-v0.10.0.md) 和 [差距清单](docs/gaps.md)。自动下载追新、外部游戏与异地服务适配仍需独立建设。

## 一键安装

在 **Debian/Ubuntu、Linux amd64** 的 VPS 上以 root 执行：

```bash
curl -fsSL https://raw.githubusercontent.com/czy-code-923/emby-cloud-runtime/main/install.sh | bash
```

自动安装系统仓库依赖和Docker，获取本仓库最新**正式 Release**，校验发布包SHA-256，安装到 `/srv/emby-cloud`，启动管理后台、Emby、OpenStrm和升级执行器，并配置每日加密备份。保留宿主机其它服务的80/443/8080端口。

首次安装通过SSH本地转发访问：管理后台 `http://127.0.0.1:13000`、OpenStrm `http://127.0.0.1:13001`、Emby `http://127.0.0.1:18096`。后台按向导创建Owner并绑定个人验证器；Emby按向导确认使用条款。OpenStrm默认口令自动替换为随机值，保存在服务器 `runtime/initial-credentials.json`，仅root可读。域名、网盘和Telegram可随后配置。

## 一键卸载

停止并移除本项目容器、网络、备份定时器和升级服务，**保留配置、数据库、媒体索引和备份**：

```bash
curl -fsSL https://raw.githubusercontent.com/czy-code-923/emby-cloud-runtime/main/uninstall.sh | bash
```

仓库改私有后也可直接使用已安装的本地执行器卸载，无需再下载脚本：

```bash
python3 /usr/local/lib/emby-cloud/manager.py uninstall
```

再次执行安装命令可使用保留的数据恢复服务。若明确要删除本项目所有运行数据、索引、备份和升级历史，使用下面的单行命令；执行后不可通过项目功能恢复：

```bash
curl -fsSL https://raw.githubusercontent.com/czy-code-923/emby-cloud-runtime/main/uninstall.sh | bash -s -- --purge --yes-delete-data
```

卸载保留宿主机Docker、其它容器/镜像和其它服务。单独保存的备份解密私钥仍保留供历史副本恢复。

## 面板一键升级

管理员进入 **系统运维 → 版本与升级**：检查最新版本，点击“一键拉取并升级”，输入当前管理员密码后确认。

升级执行器只接受本仓库已发布正式版本，通过Unix socket提供固定操作；Web容器不持有Docker socket。自动完成来源/摘要/兼容性检查、下载、停写加密备份、替换程序与镜像、服务健康检查和进度回执。失败时回退上一程序与镜像，保留数据库新数据；需要改变数据库兼容版本的发布会被拒绝并要求单独迁移。升级期间会短暂停止本项目服务，网页会自动重连。

也可在SSH中执行：

```bash
curl -fsSL https://raw.githubusercontent.com/czy-code-923/emby-cloud-runtime/main/install.sh | bash -s -- upgrade
```

仅手动确认升级，后台不会自动应用新版本。

## 管理与会员操作

“钱包、事故与对账”支持冻结、补偿、来源退款及人工对账。实际核实到账后，普通核款一键按订单快照记账并发码，商店配置和普通核款不额外要求密码；退款与高风险操作保留复核。已核销退款只撤回有来源证据的未消费权益；系统不自动向支付宝/微信转账。钱包冻结覆盖积分卡与活动扣分。24模块复用专用工作台，普通配置支持草稿校验、版本绑定发布、配置回滚及中断回执核对；不会回滚财务交易。

Bot 保留精简按钮、同消息小横图、积分月/季/年卡、在线统计、账号线路、安全码和设备停用；Mini App 增加本人待用卡码、复制按钮、圆头像和合并活动页。商店提供9项停用卡模板及3项停用支付渠道，真实价格/收款资料填写并保存后方可营业。多播放域名逐个申请证书、发布和续期，白名单线路仍按账号鉴权。详见 [v0.5操作说明](docs/v0.5-财务总控与会员操作.md)。

## 后台与方案核对

当前后台尚未实现v8.1全部外部业务。最新生产状态与每项要求见 [v0.10.0逐项验收表](docs/acceptance-v0.10.0.md)；较早的24模块结构核对保留于 [2026-11-24历史报告](docs/panel-audit-2026-11-24.md)。账户与购买网站域名可在“系统运维 → 站点与入口”修改，支持 Cloudflare DNS-01 证书申请、续期与独立的 HTTPS 发布。配置和生效状态分别显示；管理后台继续通过 SSH 安全入口使用。Mini App 菜单在账户入口发布后由 Telegram 管理页发布。

## 完整源码与完整版本

- `upstream/twilight/`：实际构建后端和管理面板的完整源码，保留原AGPL许可与NOTICE；本仓库增加了发布升级API和页面。
- `upstream/openstrm/`：固定v2.28.0的完整源码和原MIT许可证；部署使用对应官方镜像。
- `scripts/`、`deploy/`、`compose.yaml`：全部安装、卸载、发布执行器、备份与资源配置源码。
- 每个正式Release包含全量源码压缩包、Linux amd64完整分发包、独立前后端镜像包、安装/卸载入口、版本/兼容元数据和SHA256SUMS。
- Emby为厂商闭源软件，使用官方镜像并遵循厂商条款，其专有源码不属于本仓库。

CI在临时环境验证源码/构建、鉴权、恶意源与损坏包拒绝、安装、保留数据升级、健康失败回退、卸载/重装、显式清理和其它容器保留后，才公开发布版本。版本与依赖清单见 [source-manifest.md](docs/source-manifest.md)，实机结果见 [verification.md](docs/verification.md)，使用与恢复说明见 [operations.md](docs/operations.md)。

商店与会员发现的操作说明见 [商店与会员发现](docs/v0.4.7-商店与会员发现.md)（最初随未发布的 v0.4.7 编写，相关功能已合入后续正式版）；当前范围以最新验收表为准。

## 私有仓库的新 VPS 安装

已有服务器在“版本与升级”保存本仓库 Contents: Read 的细粒度 Token 后继续使用同一升级流程。新 VPS 先通过官方 GitHub CLI 登录具有仓库读取权限的账户，再运行：

```bash
gh api -H 'Accept: application/vnd.github.raw+json' repos/czy-code-923/emby-cloud-runtime/contents/install.sh > /tmp/jianwei-install.sh && GITHUB_TOKEN="$(gh auth token)" bash /tmp/jianwei-install.sh
```

Token 仅在安装进程中使用；后续面板升级凭据通过管理页单独保存，不将凭据写进命令历史或源码。当前支持 Debian/Ubuntu、Linux amd64；ARM64 尚不支持。

# 三站公共投资研究服务 · 接手进度

更新于 2026-12-03（Asia/Shanghai）。[实施计划与发布门槛](shared-investment-research.md)。

**三站试点研究版已上线，原计划未全部验收。** 各阶段的实际覆盖和剩余验收项见下方收尾表。

## 2026-12-03 收尾复核

三仓 main 与远端一致，工作区干净。生产六个被检查的服务和 socket unit 均 active。五个采集/研究定时器已加载，本轮查看时尚无首次自然触发记录。研究 socket 权限为 0660，研究进程无 TCP 监听。三个生产服务 UID 携带生产 socket 组可读取同一份 600036 快照；临时赋予 socket 组的 ubuntu 仍被进程身份校验拒绝。实时读取的策略快照引用当前仅有的生产观测历史，归档目录有 2 份快照，返回 insufficient_observed_production_history。

| 验收项 | 当前状态 | 剩余证据 |
| --- | --- | --- |
| 1. 本机访问边界 | 通过 | 已复核三站后端允许、非后端 UID 拒绝、无研究 TCP 监听 |
| 2. 统一行情 | 六标的试点通过 | 生产前复权正向命中、定时运行证据及扩面。覆盖和回退验证充分后再停重叠采集，保留未覆盖标的来源 |
| 3. 财报与分红 | 两家发行人试点通过 | 正式更正需以发行人公告核验并回放。常态与特别股息分类及更广覆盖仍缺完整生产验收 |
| 4. 策略信号 | 六标的只读研究版已上线 | PFM、TinyNest 策略登录态链路与三站用户可见结果仍待核验。真实滚动样本外验证待历史；合成测试仅验证机制 |

后续复核先检查各定时器最近一次执行结果、共享日线里的前复权覆盖与源时效，再核对实际站点登录态。继续留存可核验的报告更正、派息和行情观测，待满足留出窗口之后执行样本外验证。现阶段保留共享试点、各站回退和版本归档，保持策略只读。

## 换一个 Agent 后从这里开始

可直接交给任意 Coding Agent：

> 继续三站公共投资研究服务。先读 TinyNest 的 docs/plans/shared-investment-research.md 和 docs/plans/shared-investment-research-progress.md，再读各仓 AGENTS.md，核对三仓与生产的实际状态。从本文件首个未完成项继续。保留工作区改动。每阶段验收后，分别提交并推送三仓，再逐站发布与核验。生产只允许三个同机项目后端访问 Unix socket。每次结束汇报阶段、验证和发布状态。

| 消费者 | 本机仓库目录示例 | 已发布阶段一提交 / 记录 |
| --- | --- | --- |
| PFM | D:/Code/personal_financial_management_rust | ba10ec4 |
| invest_rogue | D:/Code/invest_rogue | c65414c |
| TinyNest | D:/Code/tinynest | 351c74a / 验收记录 e6a12db |

这些路径和短 SHA 仅作为定位线索。各仓执行 git rev-parse --show-toplevel、git status --short、git log -1 --oneline、git fetch origin --prune，再核对 HEAD 与 origin/main。按最新阶段的生产证据核对代码、运行身份和部署差异。线上当前文件和 Git 提交是各自独立的状态，不能由其中一方推定另一方。不要把生产私钥、令牌、配置或业务数据写进交接文件。

## 当前入口与运行身份

| 项目 | 阶段二工作区落点 | 生产身份与注意点 |
| --- | --- | --- |
| 共享服务 | invest_rogue 的 app/research_service.py、app/research_quotes.py、app/research_probe.py、deploy/investment-research-* | investment-research.socket 与 investment-research.service。代码安装在 /opt/investment-research，socket 在 /run/investment-research/research.sock |
| PFM | crates/pfm-core/src/jobs.rs 批量腾讯报价刷新 | ffs.service、ffs-task.service 都用 pfm-api-runtime。实际行情检查挂调度链，旧 sim_read 行情接口未注册。启用影子前仅给该 PFM 任务进程增加专用组及开关 |
| invest_rogue | app/datafeed.py 腾讯报价分支与 app/research_probe.py | invest-rogue.service 使用 invest-rogue-api-runtime。作业模板已切运行身份，生产不应重新用共享 ubuntu 启动 |
| TinyNest | apps/api/internal/api/stock_market.go、research_shadow.go、research_shadow_test.go | tinynest-api.service 用 tinynest-api DynamicUser。保留现有同源代理认证和上游 URL 白名单 |

生产拓扑、构建和运维入口见各仓部署文档。此前已用授权 SSH 核验三站后端共置。重新连接时使用已授权的运维入口。Unix socket 属组 investment-research-clients，权限 0660。比较开启变量 RESEARCH_SHADOW_SOCKET。研究服务快照变量 RESEARCH_QUOTE_SNAPSHOT、RESEARCH_DAILY_SNAPSHOT，正式启用前先采集并做内部探测。

## 从第一项未完成工作继续

- [x] **PFM 和 TinyNest 生产主机隔离探针。** 用本地改动构建隔离候选或 stage 2 影子构建。PFM 可先用 Linux ffs-task --probe-research-quotes 直接验证调度器所用的报价适配器，此命令在加载生产配置和数据库前退出。TinyNest 可先用 Linux API 测试产物运行 -test.run ^TestMarketProxyResearchLiveCanary$ -test.v，并显式配置 RESEARCH_LIVE_CANARY=1。两者均配置 RESEARCH_SHADOW_SOCKET，并以实际后端身份运行。先使研究 socket 完成热启动。记录标的、快照 ID、上游时刻及 outcome。缺少授权的已登录会话时只验收隔离路径并标明生产日志未验证。勿为影子测试触发真实交易或写账。
- [x] **生产入口与等价探针验收。** 检查正式 PFM 调度触发和 TinyNest 登录后行情代理的实际日志。隔离探针未执行正常调度流程或登录中间件。
- [x] **完成首批三站日线消费口径比对。** PFM 区分实时读取与 stock_daily_bar 持久化表，补查落库范围与缺样原因。TinyNest 要覆盖实际 raw/qfq 选择；invest_rogue 需区分腾讯与东财分支。只按同日同口径比较，汇总重叠、缺行及价格差异。可转债只使用已验证的原始日线。
- [x] **落地可切换的消费路径并扩展标的。** 明确三站各自首批启用范围、政策及回退开关。用快照读出时的年龄、行情观测时间、交易时段和日线缺失字段判别可用性。上游失败保留旧快照，但盘中陈旧快照不得被当作当前行情。已知停牌需有来源证据。
- [x] **第二阶段首批安全范围发布。** 先跑各仓正常回归及异常样本，达到计划门槛后按阶段提交、推送和逐站部署。先上线共享能力再切读路径，三站真实后端 UID 验收。记录旧采集关闭范围及生产请求量、命中率和延迟。回滚时关新读取开关、恢复受影响站点的上版 unit/代码，保留数据。
- [x] 阶段三首批财报、分红和研究证据接入与生产验收。详见文末第三阶段记录。
- [x] **第四阶段研究版上线。** 四类规则、快照留档、样本外评估工具及三站生产接入已完成。详见文末验收记录。

## 验证命令

在对应仓库按实际环境运行。Linux 可使用系统 Python 跑定向测试，Windows 的 Python 环境应使用项目 venv。线上重启、写库和源切换走各仓部署入口。

- invest_rogue：python -m unittest discover -s tests -p test_research_service.py；python -m unittest discover -s tests -p test_research_quotes.py。Windows venv 跑 tests/test_research_*.py 和 tests/test_etf.py 时用 PowerShell Get-ChildItem 展开文件列表后传给 pytest，Linux 专用 suite 另在 Linux 跑。
- PFM：cargo zigbuild -p ffs-task --bin ffs-task --target x86_64-unknown-linux-musl。Windows 直接 cargo check 的 Unix 分支不构成 Linux 验证。未配置 musl C 编译器时采用仓库的 Zig 发布链。
- TinyNest：在 apps/api 运行 go test ./internal/api 和发布所需完整检查。生产 Linux 产物用 Git 归档构建，防止 CRLF 改写内嵌迁移校验和。
- 生产只读检查：systemctl is-active ffs.service ffs-task.service invest-rogue.service tinynest-api.service investment-research.socket investment-research.service。核对 PFM /healthz、invest_rogue 本机首页、TinyNest /api/v1/readyz；内部探针用三个服务身份分别执行，并核验未授权账号失败和无 TCP 监听。

## 已验证证据

### 阶段一 · 正式生产

- 三仓提交已推送，三个正式后端 ExecStartPost 都为 0。带临时 socket 组的 ubuntu 登录账号仍被服务端拒绝。无研究 TCP 监听、公共 Nginx 代理。PFM 健康、调度器、invest_rogue 本机 HTTP 和 TinyNest MySQL 就绪均通过。
- PFM 与 invest_rogue 曾共用 ubuntu，已通过隔离权限演练和正式身份切换。PFM 验证三项只读 schema 检查；invest_rogue 验证隔离 HTTP、调度器和约 1.2 GB SQLite 副本的完整性与回滚。正式迁移前备份在运维管理的 root 专用目录。
- 研究接入的回滚与身份回滚分开。前者停研究 socket/service，移除三个 90-investment-research.conf drop-in，逐站重启；后者需要同时回退原 85-runtime-identity.conf 和写目录元数据，避免用旧账本覆盖新流水。

### 阶段二 · 本地和生产隔离

- 试点 600036（股票）、510300（ETF）、113052（可转债）。生产隔离采集时取得包含同一快照 ID 的报价，三个授权身份读到的字节相同，ubuntu 拒绝。股票/ETF 两种日线各 120 根，可转债只有原始 120 根。盘中没有纳入当日未完结日线。采集源 AkShare 新浪日历当时覆盖至 2026-12-31，超过覆盖不猜测交易日。
- 市场响应现在携带读出时计算的快照年龄，并通过 no-store 避免缓存误用。缺失、无时区或未来时间戳返回 503；正常响应体仍可按快照 ID 和字节比对。模拟上游超时保留上一份好文件；缺日显式输出，不插值。Linux 最新定向测试共 13 项通过。
- invest_rogue 研究和 ETF 回归曾通过 88 项及 3 项子测试；Windows 跳过 Linux suite。沪市转债 113052 前缀故障已先用测试复现再修复。其在生产隔离影子进程完成了三条报价比对（1 条同刻同价、2 条时点不同），股票和 ETF 的腾讯前复权各 120 条对照全部一致。
- PFM ffs-task Linux musl 构建通过。在生产用 PFM 正常连接执行只读查询，600036 和 510300 的 stock_daily_bar 各 10 个重叠日与公共原始收盘价一致，样本最新 2026-11-03；113052 在该表无行。该结论不外推到实时入口。TinyNest API 回归及实际代理处理器测试通过，影子比对不改变原生响应字节。
- 临时生产探测已清理。第一阶段正式服务健康，阶段二定时任务和影子开关尚未正式启用。
- 2026-12-03 15:36，PFM 独立报价探针、TinyNest 原生行情处理器 canary 在生产后端以各自实际 UID 运行。600036、510300、113052 各得三条同刻同价，六条均引用同一快照 e55f41d0678180551c908368d986af725defebee1732451d16b80b34ffd9e040。ubuntu 被临时 socket 拒绝。探针未加载 PFM 业务数据库，也未触发交易或登录后业务写入。临时服务和上传目录已清理，六个正式 unit 健康。
- 增加阶段二部署配置示例：market.conf 单独指定快照路径，callers.conf 仍负责调用白名单。可独立撤回行情层并保留健康探针。TinyNest API 回归通过，invest_rogue 研究和 ETF 回归 90 项、3 项子测试通过，Windows 跳过 Linux 专用模块。

### 第二阶段 · 实时报价优先读取候选

- 三仓增加受 RESEARCH_PREFER_PILOT=1 控制的实时报价路径。仅试点三只证券组成的完整批次可优先读共享，原生解析继续处理 Tencent GBK wire records。共享缺项、混合标的、超时、非当前报价或快照超过 90 秒时退回旧路径。盘中另复核每只报价距上游观测不超过 120 秒。不影响日线读源。
- 生产临时 socket 用真实收盘报价验证，PFM、invest_rogue、TinyNest 的正式 UID 读取到完全相同的兼容响应，混合批次和 91 秒过期快照返回 503，共享登录账号 ubuntu 被拒绝。临时配置已清理；生产第二阶段开关未启用。
- TinyNest API 回归和实时报价优先/回退用例通过；invest_rogue ETF 与报价测试 45 项及 3 项子测试通过，Linux service 测试 5 项通过，其中覆盖过期拒绝。PFM ffs-task Linux musl 构建通过。还须以三个原生生产入口确认优先开关命中和回退，再验收日线消费及试点扩展。

### 第二阶段 · 日线优先读取候选

- 三站增加独立开关 RESEARCH_PREFER_PILOT_DAILY=1。兼容接口仅供当天收盘确认后的试点数据使用，返回 Tencent 原始数组形状，保留成交量和 count+1 行为。日期区间请求、非试点标的、无对应复权类型、缺交易日、根数不足或盘中请求继续走旧源。TinyNest 的现有腾讯历史路径需要原始价；PFM 和 invest_rogue 的前复权试点仅接入股票和 ETF。
- 生产隔离尝试遇腾讯 qfq 返回 HTTP 501。采集改为原始与复权分别标记可用性，复权缺失不再阻断可信原始数据，未用原始代替 qfq。复跑时三个正式 UID 读取的 ETF 510300 原始 76 根与生产上游全字段逐行相同，最后日期 2026-12-03。600036 qfq 明确 503；113052 qfq、非试点和未授权账号均被拒绝。临时服务已清理。
- TinyNest API 回归、invest_rogue 报价与 ETF 47 项及 3 项子测试、Linux service 6 项测试通过。生产正式日线开关未启用，需在 qfq 可用时补同日同调整对照，并在三个实际生产入口验收命中与回退。

### 第二阶段 · 沪深覆盖扩展与正式影子配置

- 公共试点扩至六只，沪市 600036、510300、113052，深市 000001、159915、127045，覆盖两市股票、ETF、可转债。消费者仅校验大陆市场代码格式与批次上限，标的覆盖以共享快照为准；混合批次含未覆盖标的时整体回退。
- 生产隔离采集实测六只实时报价均有效，原始日线各 121 根，全部覆盖当日已收盘交易日，日线快照约 135 KB。单标的原始日线失效会显式列入 unavailable_securities，其他标的继续发布；若全部原始日线失效，保留上一份文件。
- 生产复测腾讯四个沪深股票/ETF 前复权请求仍返回 HTTP 501，四条替代东财前复权抽查出现远端断开。现有降级策略仍生效。没有用原始序列伪装复权，也没有把其他供应商数据包装成腾讯原始数值。
- 准备了三站真实业务进程的 shadow-only drop-in 模板，两个优先读取开关均为 0。正式影子发布仍需按三个站点既有上线流程，验收完成后再开小范围优先读取。TinyNest API 回归、invest_rogue 48 项报价/ETF 测试及 PFM 调度器 Linux 构建通过。

### 阶段二发布检查点 · 影子运行

先发布仅影子观察的版本，三仓都提交和推送。正式调度和登录后路径需要此版本才能产生运行日志。此检查点不等于阶段二完成，实时报价和日线优先读取开关继续为 0。记录本次启用的配置、发布证据和各回滚点，收齐真实流量证据后才进入优先读取试验。

### 第二阶段 · 生产影子检查点已发布

- 提交及远端 main 已核对。PFM 821bfe3d2876062c047ccfd8e1faa1ce7a88d818，invest_rogue 863ec4c1c830e01e0d7962bc60f89480da994236，TinyNest 9c4f202abaedf646f375aec28cef5ec8fd34bdb1。未切换前端资产。PFM 只更新调度器，TinyNest 只更新 API，invest_rogue 更新对应的后端 Python 文件。
- 研究服务先上线，共享报价、日线、日历已生成，并启用三个正式定时器。首次定时触发时间为 2026-12-04 08:20、09:30、15:20（上海时间），本次只验证定时器已装载及手动首次采集成功。三个正式身份取得同一报价快照 8c372f572c111e896a72a469277519bdc002c25f7bb9c7fd5dc5680e7bcf6bba，其他账号拒绝，socket 0660，无研究进程 TCP 监听。
- 三个正式 unit 的进程环境已验证 shadow 开启，RESEARCH_PREFER_PILOT 和 RESEARCH_PREFER_PILOT_DAILY 都为 0。PFM 与 invest_rogue 发布后用实际运行账号及已安装的适配器取六只标的，均产生日志，因采样时间不同，不能计作价格同刻一致。TinyNest MySQL 及迁移就绪，匿名行情入口 401；真实登录后影子日志待观察。PFM API 健康、调度器 active；invest_rogue 本机 200、匿名公网 302。
- 回滚点：研究服务 /var/backups/investment-research-shadow-863ec4c，invest_rogue /var/backups/invest-rogue-research-shadow-863ec4c（含 SQLite Backup API 备份），PFM /var/backups/pfm-research-shadow-821bfe3，TinyNest API /projects/tinynest/api/releases/v2-643ca1d。三个阶段二 drop-in 名称为 91-research-shadow.conf。回退影子时先撤相应 drop-in 和候选代码，数据库不常规回退。
- 线上后端摘要：PFM ffs-task 3c516c007995e789409cf1ba9040815d40d97aeff23f219b27ac14ae4194ebfd；TinyNest API 639c97fd636dde513b4a7edb02a4f912e9dd8aba174198e612f4145b38979f06。TinyNest 从 Git 归档构建并通过 go test ./...，发布前现有备份 unit 返回 success。
- 接下来观察实际调度与 TinyNest 已认证行情代理的影子日志，复核 qfq 源恢复及所有首批消费回退条件，再逐站启用优先读取。阶段二完成之前保留旧采集。

### 第二阶段 · invest_rogue 生产报价试点启用

- 真实运行日志先确认 invest_rogue 的影子钩子产生了报价记录。再以线上实际账号运行正式已安装的行情函数：六只试点在新快照下命中共享，直接上游请求计数为 0；模拟 socket 不可用，六只全部成功回退且直接上游请求计数为 1。
- 生产只给 invest-rogue.service 安装 92-research-pilot.conf，实际进程 RESEARCH_PREFER_PILOT=1、RESEARCH_PREFER_PILOT_DAILY=0。重启后本机 HTTP 200 和公网匿名 302 均正常。回到影子版时移除该 92 drop-in，daemon-reload 后重启 invest-rogue.service，保留 91 drop-in。
- PFM 调度和 TinyNest 真实登录后日志尚无新增证据，两个站维持影子配置。三个采集定时器的首次自然触发仍在下个交易日。本次试点不等于全站行情切换；大批次与超出六只试点的批次仍按已有规则退回原源。

### 第二阶段 · invest_rogue 混合报价批次已发布

- invest_rogue 提交 01e4730c88d5073088f1b7627963f5eb12aa5837 已推送并部署。公共服务新增显式 partial=1 兼容模式，只返回符合覆盖与时效条件的标的。invest_rogue 使用命中子集并批量查询剩余代码，保持输入顺序；PFM 和 TinyNest 仍用原整批模式。
- 线上使用正式 Python 环境、实际服务 UID 和已安装代码验证混合 600000、600036、159915。日志显示共享命中 2，只向腾讯请求 600000。模拟 socket 不可用时仅发起一次原三标的批量请求。严格模式向 TinyNest 请求混合未覆盖批次仍返回 503。
- Windows 回归 95 项通过、3 项子测试通过，Linux socket 6 项通过。共享服务及三站现有正式 unit 均 active。增量回滚文件和 SQLite Backup API 备份保存在 /var/backups/investment-research-mixed-01e4730。阶段二完成条件仍以本文件清单为准。

### 第二阶段 · 六标的生产验收完成

- 三站正式进程已经配置两个独立市场优先开关。PFM 与 TinyNest 也按缺失子集请求腾讯，保留同源、标的顺序和过期回退。标的范围为沪深股票/ETF/可转债各一只，未覆盖的其它标的沿用原源。
- 已提交、推送并部署：PFM 调度器代码 ef5ea5f，产物 SHA-256 1da9ec8d35f98b545db9c22f2b27203da40fc889e4f86148e854dc4ce3ef09fe；invest_rogue 和研究服务运行代码 01e4730；TinyNest API 版本 d9a5393，产物 SHA-256 d927186f4f7dde5af6fd1c63222bc8549c26c46054c120ade076a52a86b3ce37。配置及后续验收测试分别记录在 PFM 1a236b9、invest_rogue dd5747e 和 0d4ef0a、TinyNest faa802b。
- TinyNest 真实已登录请求日志先验证 600036、510300 的多次同刻同价；之后在生产主机以实际 UID 调用现有处理器，混合批次共享 1、上游 1，510300 收盘原始日线实际命中。未用隔离探针冒充登录请求。PFM 用线上同一产物的只读探针验证共享 6、上游 1，以及 socket 断开回退，正常调度器已启动；未强制运行会重算持仓成本的盘后任务。invest_rogue 正式进程已有混合批次命中，独立生产探针还核对断开时发起一次原始批次请求。
- 原始日线字段已逐行对照；前复权用此前实际可用时股票和 ETF 各 120 条同源记录、正常与降级路径测试，并增加除权场景的原始/复权差异用例。本轮腾讯仍为 HTTP 501，东财正向备选断开，Sina 股票前复权只到前一交易日且 ETF 取复权错误。研究服务返回 unavailable/503，消费者回退；当前不存在共享前复权命中证据。
- 三站和研究服务均 active，TinyNest MySQL 就绪，三个后端可读 socket，ubuntu 被拒绝。保留原采集用于未覆盖及故障回退；六标的命中已避免本可重复的直连请求，未统计全市场节省量。
- 回滚点：PFM /var/backups/pfm-research-pilot-ef5ea5f，TinyNest /projects/tinynest/api/releases/v2-9c4f202。PFM 与 invest_rogue 的日线开关变动可从 /var/backups/research-daily-preference-stage2 回退。只需关掉优先读取时，可移除各站新的 92-research-pilot.conf 后逐站重启，保留 91 影子配置。共享采集与服务回滚界线见先前检查点。
- 运维观察项：下个交易日核对定时器首次自然触发、真实 PFM 定时任务的命中计数以及 TinyNest 已登录优先读取日志，记录前复权源恢复与扩面指标。下一阶段从公告/财报/分红数据契约开始。

## 第三阶段 · 生产验收完成

- 首批发行人是招商银行 600036 和平安银行 000001。各收录最新 48 期财务指标，分红分别有 26 和 29 条。首批范围为 A 股公司财报和分红，ETF 分派、可转债付息与其他未覆盖标的继续原路径。
- 研究服务通过原 Unix socket 提供版本化证据和旧格式兼容接口，独立 SQLite 权限 0600。财报报告期、披露日、供应商更新日和观察时点独立。可回放自实际观察起留存的批次，首次采集前没有可证明的历史版本。规则生成同比和经营现金流证据，供应商字段变动不自动标成正式更正。估值假设、模型解读与策略信号留给阶段四。
- 分红按预披露、预案、批准、实施等源状态记录，按每十股转换为每股，除息与付款分开；没有发行人证据的付款保持未核验。招商银行 2025 年中期 1.013 元/股及末期 1.003 元/股的 A 股派息核对到 2026-01-16 和 2026-07-10。官方披露：[招商银行三季报](https://www.sse.com.cn/disclosure/listedinfo/announcement/c/new/2026-10-31/600036_20261031_5IA8.pdf)、[招商银行股本与分红](https://www.cmbchina.com/CMBIR/intro.aspx?curchnl=struc&type=StockInfo)、[平安银行三季报](https://static.cninfo.com.cn/finalpage/2026-10-24/1225620609.PDF)。
- 三仓均已提交、推送并部署。PFM 调度器 81916ca，生产产物 SHA-256 为 04fbdfc0176085eb3b53e0a3eb011f29be9f592b34d647071dbc354d1d23fcf3；invest_rogue 与公共服务 f9513d1；TinyNest 后端 15d5e66，产物 SHA-256 为 c44e1170711fb100aded0381f1b990ffa6a8a290ebe7c660e60bd87d6eb91fd7。未发布前端资产。
- 三个正式 UID 分别读取两个股票并取得相同快照 ID。PFM 和 invest_rogue 以生产实际账号调用原生适配器，TinyNest 以实际 UID 调用行情代理处理器，三站分别命中两股的财务和分红（各四次）。未以 canary 代称真实登录页面点击。正式进程均启用 RESEARCH_PREFER_DISCLOSURES=1，TinyNest 就绪和匿名边界验证通过，未授权 ubuntu 无法读 Unix socket。首轮采集已运行，定时器首次自然触发预计 2026-12-03 21:45。
- Windows 研究和 ETF 回归 98 项通过，Linux socket 6 项通过，TinyNest Go 全量与 Linux 生产构建、PFM 调度器 musl 构建通过。生产前两次采集分别发现财务接口页数限制、个别调用超时，最终以较小的最近报告窗口和有界重试验证两股各四组证据完整。存在交易所披露与供应商输入不一致时，以官方来源核对，不由分析自动修改数据。
- 回滚点：共享服务 /var/backups/investment-research-disclosures-f9513d1，invest_rogue /var/backups/invest-rogue-disclosures-f9513d1（含 SQLite Backup API 备份），PFM /var/backups/pfm-research-disclosures-81916ca，TinyNest /projects/tinynest/api/releases/v2-d9a5393。按站移除 93-research-disclosures.conf 并重启即可停用共享披露读取；不要删除已积累的证据数据库。正式更正的公告级覆盖和其他标的扩面为后续研究增强，不等同于已经验证了供应商提供的整个历史。

### 阶段四 · 研究版正式生产

| 项目 | 已推送并部署的代码 | 受认证后端入口 | 回滚位置 |
| --- | --- | --- | --- |
| 共享服务 | invest_rogue 的 2b2c31c | Unix socket 上的 GET /v1/research/signals?symbol=sh600036 | /var/backups/investment-research-signals-2b2c31c |
| PFM | bca5211b67d29d8b908d91758a5fdf3abeb62ed1 | GET /api/account/invests/research-signals?symbol=sh600036 | /var/backups/pfm-research-signals-bca5211 |
| invest_rogue | 58b3680b7fa333418dc5ae510e81d9527f763e31 | GET /api/paper/research-signals?symbol=sh600036 | /var/backups/invest-rogue-signals-58b3680 |
| TinyNest | 09fb097f264b7a855ff040875b31c4b98ac1e848 | GET /api/v1/stock-market?research_symbol=sh600036 | /projects/tinynest/api/releases/v2-15d5e66 |

- 四类规则版本为 research-strategies-v1。中期与长期分别使用前复权 20/60 和 60/120 日窗口。永久红利使用可验证的上一财年派息、4% 初筛门槛和正利润。价值规则以市净率不高于 1、报告期 ROE 不低于 10% 和正利润初筛。这些阈值是当前规则的设计参数，后续改动需升版本并单独评估。银行保留资产质量复核，ETF 只评估趋势，可转债保留独立转换、赎回和信用研究要求。每项返回状态、依据、复核期限和失效条件。
- 三个实际服务身份读取六个试点标的均返回同一批次 5e0e876900a9c4b36016653044b8cb0977d6649bdd0180cf2797e71ae7eede06。24 项评估中，12 项不适用，9 项证据不足，2 项研究候选，1 项观察。所有结果的 order_enabled 为 false。普通 ubuntu 账号访问共享入口被拒，研究进程无 TCP 监听。
- PFM 健康和调度、TinyNest 就绪与 Invest Rogue 首页通过。三个应用的匿名访问被拒。Invest Rogue 使用生产可信代理鉴权链取得 200；PFM 与 TinyNest 的接入证据为路由测试、生产匿名拒绝和真实服务身份探针，用户浏览器登录态未实测。
- PFM API SHA-256 为 3f13154747f4accae27cbbb36d123adcaea2a87cc6a7161fb4721ba20b98f6ba。TinyNest API SHA-256 为 eb318bf97e314b804acf523023fc6e344690468f286c405936b32ae149c169a5。初次共享发布因缺少查询解析导入已回滚，补 Unix socket 集成测试后重新部署。Invest Rogue 生产纸面交易模块与主干有版本差异，全文件替换已回滚，最终仅安装独立研究路由并在生产原模块末尾挂载。回滚站点可移除该阶段的 94-research-signals.conf 并恢复对应代码/二进制，保留数据库和归档。
- investment-research-signals.timer 已启用，上海时区工作日 15:35 和每日 22:00 刷新；已有手动生产快照。版本留档在 /var/lib/investment-research/signal-history。

### 后续研究验证

- [ ] **真实历史样本外评估仍待数据。** 继续累积按当时可见口径记录的复权行情、披露更正、派息和可交易性历史。用 invest_rogue 的 research_signals.py 样本外评估工具在独立留出窗口测试，记录下一可交易开盘、成本、股息、基准、换手和回撤。合成数据已用于检验时间边界与成本机制。当前真实样本不足，尚无策略绩效结论，保持只读研究状态。

## 2026-12-04 生产续验

- 行情、日线、交易日历、披露和信号五个生产定时器均有自然触发记录，最近一次任务均为 Result=success、ExecMainStatus=0。三个站点后端、PFM 调度器和共享服务均 active。
- 12 月 4 日共享日线快照中，600036、000001、510300、159915 各有 121 根前复权和 121 根原始日线，113052、127045 各有 121 根原始日线。前复权采集证据已补齐，三站生产业务入口实际命中和同口径逐行对照仍待记录。
- 15:35 信号定时任务已生成 12 月 4 日批次。24 项结果中，研究候选 4、观察 7、证据不足 1、不适用 12。策略快照归档 4 份，真实样本外验证仍为 insufficient_observed_production_history。
- Invest Rogue 已有机器人、模拟盘及常规和自适应训练任务。训练定时器有生产触发记录，本轮未将触发记录计作模型训练成功或晋级证据。三站策略提醒与完整机器人迭代链是后续独立验收范围，见实施计划。

### 机器人扩展 · 第一批复盘口径

Invest Rogue e404c61 已推送并部署。复用既有模拟买入和日报任务。日报及机器人概览分别计算盈利因子与盈亏比，卖出成交持平单列。盈亏比以盈利成交平均净盈亏除以亏损成交平均亏损绝对值，任一组缺样时为空。旧日报保留原始版本。统计单位为卖出成交，整仓周期报表仍待实现。生产只读概览验证返回新增字段，服务 active。回滚文件在 /var/backups/invest-rogue-robot-e404c61/robot.py。该发布无数据库迁移。版本追溯和三站提醒未上线。

### 机器人扩展 · 整仓周期复盘

Invest Rogue a6e0457 已推送并部署。GET /api/robot/cycles 按当前同步周期内的成交归集从建仓到清仓的完整周期，支持加仓和分批卖出。以扣除成交费用的交易现金流计算，不含股息。镜像期初仓位、未平仓和不一致流水不进入已平仓绩效。旧同步记录若与成交同秒则返回边界不明。专项 10 项通过。生产接口验证返回完整闭合 0、未闭合 10、镜像排除 4、不一致 0。回滚文件位于 /var/backups/invest-rogue-cycles-a6e0457。日报归档、模型与 Skill 版本追溯、三站页面提醒仍待实施。

### 机器人扩展 · 整仓周期日报归档

Invest Rogue ed9a3ff 已推送并部署。既有定时日报保存当时的整仓周期指标，包括闭合、未闭合、排除样本、扣费净盈亏、胜率、盈亏比和盈利因子。旧日报保留原文。同日重复生成不覆盖已存在的日报。机器人和研究信号专项 15 项通过，生产整仓接口及日报渲染器已用当前数据验证，下一份自然触发的日报仍待验证。回滚点为 /var/backups/invest-rogue-daily-ed9a3ff。模型和 Skill 版本追溯、三站提醒仍待实施。

### 机器人扩展 · 模型训练来源归档与剩余步骤

Invest Rogue c44014f 已推送并部署。新训练模型通过既有模型列表返回训练样本摘要哈希、机器人版本、scikit-learn 版本、切分方法及训练与测试的平仓时间范围。旧模型不补写。专项 16 项通过。生产模型接口正常，本轮未触发训练，首条自动归档仍待确认。复查最近两份生产日报（12 月 3 日和 4 日）尚未包含整仓周期段，首次自然生成验收仍开。发布回滚点为 /var/backups/invest-rogue-lineage-c44014f。

按模拟盘范围，剩余 5 个可验收步骤：

1. 完整版本追溯与详情页。按决策冻结并展示实际 Skill、prompt、规则、checklist、模型与版本。
2. 候选训练及晋级评估。独立时间留出、防止标签跨窗、基线比较、可回放和可回滚；合格历史是验收依赖。
3. 统一提醒事件。生成建仓、加仓、减仓和创建网格事件，处理去重、到期、撤回和版本引用。
4. 三站页面接入并逐站发布，验收登录权限、展示和通知行为。
5. 生产联合验收。验证实际定时日报与模型归档、真实样本外结果、三站登录链路，并关闭原计划尚缺的行情及披露生产验收。真实样本不足时该门槛继续保留。

### 机器人扩展 · 模拟成交决策追溯首批

Invest Rogue 49bf0ce 已推送并部署。模拟盘跟随建议成交时，在同一事务记录建议 ID、分线、执行规则版本、报价时效、限价、数量和已通过的风控检查。可在现有决策接口读取。执行检查未调用模型或 prompt，字段保留空值，不回填历史。网格、拒绝决策、生成建议的 Skill 与模型血缘以及可点击详情仍待覆盖。专项 16 项通过；生产决策接口通过，首笔自然产生的带追溯成交仍待观察。回滚文件位于 /var/backups/invest-rogue-trace-49bf0ce/robot.py。剩余五个验收步骤数量不变，第一步已完成部分后端证据采集。

### 机器人扩展 · 单条决策详情 API

Invest Rogue 352773f 已推送并部署。GET /api/robot/decisions/{decision_id} 通过既有机器人路由提供结构化归档，明确区分已记录、未记录、无法解析及未知版本，响应禁止缓存。历史模型、Skill 和 prompt 不补写。专项 17 项通过。生产验证已存在的决策返回 not_recorded、缺失 ID 返回 404、服务 active；带新证据的自然成交仍待验证。回滚目录为 /var/backups/invest-rogue-detail-352773f。剩余五步的第一步继续进行，点击详情与建议生成阶段血缘尚未完成。

### 机器人扩展 · 页面决策详情入口

Invest Rogue 1407cc2 已推送并发布前端。机器人当日决策行增加「查看详情」，显示已有的执行规则版本、建议编号、分线与检查清单，并分别提示历史证据未记录、不可读、版本不支持及请求失败。以生产前端版本为基线补丁发布，回滚至 20261203-robot-cash-ai-ff56880 的 app/static。JavaScript 语法检查通过，生产 current 已切换且静态资源、决策接口匿名均返回 401。真实登录点击未跑，建议生成阶段的 Skill、prompt、模型和版本仍待追溯。

### 机器人扩展 · 模拟成交决策卡规则证据

Invest Rogue ffaf6c4 已推送并部署。自动跟随建议成交时，在同一事务保存当时决策卡的规则版本、通过、失败及未核实检查项和数据时点，供已有详情接口返回。旧记录不补写。专项 17 项通过，生产决策接口正常，带新增证据的首笔自然成交仍待验证。回滚目录为 /var/backups/invest-rogue-gate-ffaf6c4。生产复核仍为完整闭合 0、开放 10、镜像排除 4，模型列表为空，最近三份日报尚无整仓段。五步验收清单继续有效，新增决策卡字段尚未显示于页面。

### 机器人扩展 · 决策卡检查项页面

Invest Rogue 86483fe 已推送并部署前端。决策详情展开后可查看归档的门禁规则版本、通过／失败／待核验检查项及可读数据时点。JavaScript 语法检查通过，生产 current 已切换，静态文件及 API 匿名请求返回 401。回滚到 robot-decision-1407cc2。生产最近 20 条决策仍无新增决策卡证据，真实登录点击待验。最近三份日报仍无整仓段，模型数为 0，完整闭合周期为 0；候选训练、提醒与联合验收均继续保留。

### 机器人扩展 · AI 复核模型回执及提示词

Invest Rogue 后端 c41a07e 和前端 aa754ae 已推送并上线。成功的 AI 建议复核保存实际请求和服务商返回的模型标识、提示词版本、静态系统提示词以及完整请求 SHA-256。请求中的组合上下文不进入该归档字段。模拟成交归档当时决策卡使用的 AI 复核证据，详情页可读。29 项专项通过，含备用模型回执；生产接口健康、匿名访问拒绝，未经自然 AI 复核和成交验证。后端回滚目录 /var/backups/invest-rogue-review-c41a07e，前端回滚 robot-decision-86483fe。独立 Skill 版本档案、真实登录点击和后续四步验收未完成。

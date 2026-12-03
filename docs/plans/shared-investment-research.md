# 三站公共投资研究服务实施计划

## 发布规则

每阶段在三仓分别完成业务接入、回归与审查，按阶段提交和推送。生产先发布兼容的共享服务，再逐站发布后端，确认上一站健康后再推进。记录三仓提交、服务版本、生产探测结果及回滚点。三个消费者和共享服务全部验收后，阶段才算完成。失败时停止后续切换，恢复该阶段上一版应用与配置，保留可兼容的新研究数据。账本和真实成交由原站负责。

## 阶段一 · 本机访问边界和客户端

- 核验三站后端实际共置、各自的 systemd 单元和独立 Linux UID。若任一后端在另一台主机，先解决共置，服务继续保持本机边界。
- 研究服务作为独立 systemd 进程，只创建 Unix stream socket，无 TCP 监听。目录与 socket 通过专用组授权，服务再次以 SO_PEERCRED 校验三个服务 UID。三个 UID 必须各不相同，专用账号不能用于其他工作负载。应用服务账号和对应 UID 由生产配置注入。
- 三站增加仅后端使用的客户端，配置 socket 路径、短超时和有限响应大小。健康诊断在内部运行。公开代理、SSH 转发、浏览器和通用 API 网关均无研究服务路由。
- 验收用真实服务 UID 请求成功，其他本机 UID 被拒绝，公网无监听或代理路由。验证三站既有登录和业务健康。首次上线只开放内部连通性与版本检查。

## 阶段二 · 统一行情和证券主数据

- 公共服务统一采集证券身份、报价、日线、交易日历和复权因子。存储原始源、数据时间、类型和质量状态，提供批量只读快照。
- 三站先影子比对，再启用同一快照。样本覆盖 A 股、ETF、可转债、停牌、除权和上游故障。明确源失败、数据缺失及 stale 的页面行为。
- 三站生产对照通过后停掉已被完整替换的采集任务。记录单位时间上游请求量、命中率和延迟。

## 阶段三 · 财报、分红和研究证据

- 统一报告期、披露时间、更正版本、分红状态及特别股息。保留公告来源和数据快照 ID。
- 程序计算指标，模型输出带证据的财报变化和估值假设。结果按快照与分析版本复用。
- 三站对照财报更正、预案与实施、跨年派息、补发与缺失情形。历史回放按当时可见版本取数。

## 阶段四 · 策略信号及生产切换

- 分别实现中期波段、长期波段、永久红利、价值投资。按证券类型筛选适用策略，输出依据、状态、触发条件、失效条件和复核日期。
- 按历史可用信息滚动样本外回测，纳入成本、停牌和成交约束。与各自基准对照，记录回撤、换手、收益及股息现金流。未达到发布标准的策略保留研究状态。
- 三站对同一快照、策略及版本返回相同信号。各站以自身账本和风控消费信号。生产逐站切换后观察稳定性，并撤除已替代的旧逻辑。

## 当前执行记录

- 已核对三仓工作区及远端，三仓当前分支为 main。
- PFM 与 invest_rogue 的部署文档指向同一后端。TinyNest 生产后端与三站 Linux UID 仍需通过生产会话实测。
- 当前机器对文档所列后端进行非交互 SSH 登录，返回 Permission denied (publickey,password)。生产阶段验收待可用的已授权登录会话。
- 首阶段本地实现放在 invest_rogue 仓库，由独立 systemd 单元运行。当前仅有健康接口。Linux 实测三个白名单 UID 均收到 HTTP 200，其他 UID 与直接以 UID 0 发起的请求被拒绝。该测试验证直接请求的身份判断，生产宿主特权仍属于运维信任边界。
- invest_rogue 与 PFM 的 projects-ffs-2g 部署模板都使用 ubuntu。若生产同样共享 UID，必须先核清服务目录、数据库和配置文件权限，再为各消费者配置独立服务账号。不得将共享 ubuntu UID 加入白名单替代该验收。
- 本阶段仍缺三站客户端接入与生产验证，尚未达到三仓提交、推送和发布条件。

### 继续实施 · 2026-12-03

- 已使用授权 SSH 会话登录前后端。后端实测 ffs.service、invest-rogue.service、tinynest-api.service 均在同一 Linux 主机且 active。前两者实际使用 ubuntu，TinyNest 使用 tinynest-api。
- 在同一生产后端通过临时 systemd socket unit 运行原型，三个测试 UID 均返回 200。额外 UID、root 直接请求和当前共享 ubuntu UID 均未取得响应。PowerShell 管道在末尾附加 CR，导致远端试验脚本退出非零。各项探测输出已产生，随后的独立查询确认临时 socket 和 units 均已清理，三个现有后端仍 active。
- 源码归 invest_rogue。正式服务将从 root 管理的 /opt/investment-research 加载已提交版本，避免让消费者的应用账号改写鉴权程序。
- 正式切换共享 UID 前需验证现有生产目录的读写归属。PFM 主配置为 ubuntu 所有且 0600，invest_rogue 的 .env 为 0600、数据和模型目录为 0700。切换不能只改 systemd User。先在隔离副本复验启动、只读查询和调度权限，核对发布与回滚脚本对用户和属主的假设，再逐站切换。

### 独立账号迁移演练

- PFM 的 ffs.service 和 ffs-task.service 当前均使用 ubuntu。调度器持有 runtime/executor.lock，并与 API 共用日志及配置目录，身份与写权限需要成组切换。
- invest_rogue 的 API 同时持有 SQLite 主库、WAL 和 SHM，训练单元也使用 ubuntu 并访问同一项目目录。正式切换时同时核对定时任务和看门狗，按现有应用流程备份后再切换。先保留旧 systemd 配置和文件元数据快照，失败时恢复这两项。
- invest_rogue 仓库增加了 Unix socket 健康探针。Linux 端到端用例已覆盖白名单身份经该探针读取真实健康响应。部署时套接字补充组只赋予三个 HTTP 后端 unit，共用业务状态的调度 unit 按各应用身份运行。
- 生产隔离副本演练通过。两个拟用 UID 可以读取各自 0600 配置副本，交叉读取失败。通过 SQLite Backup API 从只读源生成约 1.2 GB 副本，新 UID 执行 quick_check、事务写入和回滚均通过。首次使用容量较小的 /run，备份失败后清理，改用 /var/tmp 重跑成功。试验副本已清理。
- 正式预置了无交互登录权限的 pfm-api-runtime、invest-rogue-api-runtime、investment-research 账号，专用 socket 组没有持久成员。未切换任何业务进程的身份。
- 生产 TinyNest 使用 DynamicUser，UID 会在重新激活时变化。服务现在按请求解析 tinynest-api 的当前 UID，固定 UID 仅用于 PFM 与 invest_rogue。已在生产临时 systemd socket 上以两个新账号和当前 TinyNest 身份运行仓内探针，均通过。给 ubuntu 临时附加 socket 组后仍被服务拒绝。临时服务已清理。
- 三仓已分别加入 HTTP 后端专用 systemd drop-in 模板。探针失败可在服务日志中看到，既有网站启动不依赖研究服务可用性。下一道验收为两个业务账号的应用启动、调度和回滚演练。
- 以 pfm-api-runtime 运行 PFM 的 check-runtime、check-page-snapshots、check-cockpit，三项均通过。invest_rogue 以新账号在隔离网络中启动实际 HTTP、SQLite 和调度器，均通过。
- 已完成 PFM API/调度器和 invest_rogue API/后台 job 模板的生产身份切换。PFM 健康接口 200，调度器新 UID 已核验。invest_rogue 本机首页 200，公网匿名入口返回登录重定向，五个定时器已恢复。生产 SQLite 和 PFM 配置回滚备份保存在 root 管理目录。正式 socket 与三站接入配置待发布验证。

### 阶段一完成 · 2026-12-03

- 三仓 main 已推送。PFM ba10ec4，invest_rogue c65414c，TinyNest 351c74a。发布内容是研究服务、运行身份与三个后端的内部探针。
- 正式 socket 已启用，权限 0660，属组为专用客户端组。三个正式后端的 ExecStartPost 探针退出码均为 0。给共享登录账号 ubuntu 临时附加 socket 组仍被拒绝。生产未发现研究进程的 TCP 监听，也未发现公网 Nginx 到该 socket 的代理。
- PFM 健康 200，调度器 active。invest_rogue 本机 HTTP 200，公网登录重定向符合既有行为。TinyNest 本机 MySQL 和迁移就绪检查通过。
- 回滚服务接入时停用 research socket 和 service，移除三个 90-investment-research.conf drop-in，daemon-reload 后逐站重启。账号迁移可独立回退，依据两个 root 专用回滚目录中的备份及既有 85-runtime-identity.conf 配置。账号回退不以覆盖上线后的账本为常规手段。
- 第二阶段尚未发布。阶段一的 API 仅提供内部健康和版本检查。

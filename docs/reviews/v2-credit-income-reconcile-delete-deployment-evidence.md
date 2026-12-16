# V2 信用卡收入抵减与对账删除上线证据（2026-12-16）

本文件记录一次已实际执行的生产 A/B 发布。不含服务器地址、域名、口令、会话或密钥。

## 1. 结果摘要

| 项目 | 结果 |
| --- | --- |
| 执行时间 | 2026-12-16 10:20–10:25 CST |
| 代码提交 | `157163c66d5274f3d74c52a20155105db5c313cd`（`Allow credit card income and delete rows from statement reconciliation`），前一提交 `0e0f172` |
| 远端 | `origin/main` 由 `0e0f172` fast-forward 到 `157163c`，无强制推送、无合并提交、未创建发布 tag |
| 功能 | 收入流水可提交信用卡账户（借 `2010:<卡>` / 贷 `4010:<分类>`），按信用卡债务减项抵减应还；对账弹窗净额计入信用卡收入，支持删除流水（只写冲正）并清理/重关联 `statement_details` |
| 本地门禁 | `go test ./... -count=1`、`go vet ./...`、`go build ./...`、`go mod tidy -diff` 通过；`npm.cmd run typecheck`、`npm.cmd run build` 通过；Playwright **129/129** 通过；`python scripts/verify-brand.py` 通过；`git diff --check` 通过 |
| 数据库迁移 | **无新增迁移**；生产 `schema_migrations` 仍 37 行（`MAX(version)=37`），`schema_meta.baseline=v2`；部署前后账本与身份计数逐值不变 |
| 部署前备份 | `tinynest_v2-20261216T022052Z.sql`，13,718,325 字节，SHA-256 `a5a271960e81179f58bffca28e358066b57f23c7b3e95fcaa82fc1a34fd8d077`；sidecar 校验 OK，含 `schema_meta` baseline 标记行 1 处 |
| 后端 | `releases/v2-157163c`；回退点 `releases/v2-0e0f172`；`tinynest-api` 14,278,840 字节 SHA-256 `b74dec8d9424d1e058b948a45ab8f7f68dca3dc99f5ce7e05bfc09910b9ade49`；`pfm-sync` 10,096,824 字节 SHA-256 `4fb51c888638b176009041f6bac27c938b2bd61e14992778fea878c0abb15259` |
| 前端 | `releases/v2-157163c`；回退点 `releases/v2-0e0f172`；`web.tar.gz` 1,006,962 字节 SHA-256 `cb3e036e4529fda0931e6b732bf75de6e414d14db273b85cfc69b9dbac9f070f`；`index.html` 1,186 字节 SHA-256 `ec86cdfd061d68a58a6e27d47f48a04fd8f9f38c979d19368255e87956454f22`；`assets/index-DNTBJhyd.js` 170,516 字节 SHA-256 `a93efdff0b65c018af1de7e11023d9ef4a7597eb8739b6d4fa94537bef4c462d`；`assets/index-D0w-0cbl.css` 41,369 字节 SHA-256 `59c7153ed5f4bcdf1da6e512bad2569d54c73be1b476849dbaa0043dbc7a7190`；`assets/AssetsView-C0KO0-6Z.js` 158,303 字节 SHA-256 `8a673d8b405784562f8fd0c1cabe898f94e6f37973955ba785ccb3c155bac771` |
| 后端健康检查 | B 机回环 `/api/v1/healthz` 200（`phase=v2`、`status=ok`）；`/api/v1/readyz` 200（`check=mysql_ping_and_migrations`、`status=ready`）；未登录 `/api/v1/accounts`、`/api/v1/credit-statements`、`/api/v1/transactions` 均为 401 |
| 公开站点 | 经 HTTPS 取回的首页、入口 JS、入口 CSS 的 SHA-256 与本地构建逐字节一致；首页引用 `index-DNTBJhyd.js` 与 `index-D0w-0cbl.css`；公开 `/api/v1/healthz`、`/api/v1/readyz` 200；匿名受保护接口 401；Nginx 以 `web/current` 为 root，配置未改、未 reload，进程运行中且 `nginx -t` 通过 |
| 回滚点 | A 机 `releases/v2-0e0f172` 与 B 机 `releases/v2-0e0f172` 均保留；本轮无数据库 DDL/DML；数据库回滚点为部署前转储 `tinynest_v2-20261216T022052Z.sql`（含 `.sha256`） |

## 2. 实际执行顺序

1. 只读核对 A/B 当前版本与生产数据库状态，记录部署前快照（见 §3）；生产当时前后端均为 `v2-0e0f172`。
2. 触发 B 机 `tinynest-backup.service`（`Result=success`、`ExecMainStatus=0`），产出 `tinynest_v2-20261216T022052Z.sql` 与 `.sha256`；`sha256sum -c` 输出 `OK`，`schema_meta` baseline 标记行 1 处、`CREATE TABLE` 58 处。
3. 从 `git archive HEAD` 导出的 LF 源码树构建：Go 1.25.2，`CGO_ENABLED=0 GOOS=linux GOARCH=amd64 go build -trimpath -ldflags "-s -w"`；前端为本机 `npm.cmd run build` 产物，打包为 `web.tar.gz`。本地计算并核对 §1 的全部摘要。
4. B 机：上传 `tinynest-api` 与 `pfm-sync` 到临时目录，远端 `sha256sum` 与本地逐字节一致；安装到 `releases/v2-157163c`（`0755`），原子切换 `api/current`（`ln -s` + `mv -Tf`），重启 `tinynest-api`；验证 `active`、`Result=success`、`ExecMainStatus=0`。
5. B 机启动日志：`INFO database ready applied_migrations=[]`、`bootstrap endpoint disabled by operator configuration`、`TinyNest API started listen=127.0.0.1:8787 phase=v2`；`current/pfm-sync` 存在且可执行，`tinynest-pfm-sync.timer` 为 `active`。
6. A 机：上传 `web.tar.gz` 到临时路径，远端 `sha256sum` 与本地一致；解包到 `releases/v2-157163c`，目录/文件权限设为 `0755/0644`、属主统一为 `root:root`，同时保留归档 `157163c-web.tar.gz`；原子切换 `web/current`（`ln -s` + `mv -Tf`）。
7. 公开 HTTPS 核验：经 A 机本机解析取回首页、入口 JS、CSS 与发布目录/本地构建摘要一致；首页仅引用新入口 JS/CSS；健康与就绪检查 200，匿名接口 401。
8. 清理上传临时文件；保留新旧 release 目录。

## 3. 生产数据库前后快照

部署前后在同一 MySQL 运行时库执行只读聚合查询，结果逐值一致（中间无迁移、无 DDL、无写入）：

| 指标 | 部署前 | 部署后 |
| --- | --- | --- |
| `schema_migrations` 行数 | 37 | 37 |
| `MAX(version)` | 37 | 37 |
| `schema_meta.baseline` | `v2` | `v2` |
| `journal_entries` | 12,591 | 12,591 |
| `journal_lines` | 25,182 | 25,182 |
| `transactions` | 12,489 | 12,489 |
| `journal_lines` 借方合计（分） | 1,523,534,433 | 1,523,534,433 |
| `journal_lines` 贷方合计（分） | 1,523,534,433 | 1,523,534,433 |
| `users` | 3 | 3 |
| `households` | 3 | 3 |
| `card_statements` | 2 | 2 |
| `statement_placeholders` | 0 | 0 |
| `statement_details` | 0 | 0 |

借贷合计相等，部署前后没有计数变化。

## 4. 本轮功能验证

- 后端新增/更新用例覆盖：信用卡收入写 `CreditIncome` 分录并可更正/冲正（`TestCreditIncomeReducesLiabilityAndCanBeCorrectedOrReversed`）；信用卡收入抵减当前账单应还（`TestCreditIncomeReducesCurrentBill`）；出账后信用卡收入抵减银行账单差额（`TestCreditIncomeAfterCloseReducesBankBill`）；邮箱账单对比净额计入信用卡收入（`TestEmailStatementComparisonNetsCreditIncome`）；删除已匹配明细流水后使明细可重新入账（`TestDeletingMatchedLedgerRowInvalidatesStatementDetail`、`TestStatementDetailDeleteFollowsCorrectionAndAllowsReimport`）。
- 前端 E2E 新增用例 `credit income posted from the entry sheet nets the bill and can be deleted from reconciliation`：通过记账面板在信用卡上录入收入，验证对账净额与行展示；验证删除的取消/确认流程、删除后行移除与净额/差额更新，以及后端流水已被冲正。全量 Playwright **129/129** 通过。
- 本轮部署未改 Nginx 配置、未执行数据库迁移。

## 5. 回滚点

| 对象 | 回滚方式 |
| --- | --- |
| 后端 | 将 `api/current` 切回 `releases/v2-0e0f172` 并重启 `tinynest-api`；本轮无新增迁移，旧二进制可直接在现有库启动 |
| 前端 | 将 `web/current` 切回 `releases/v2-0e0f172`；Nginx 以 `current` 软链为 root，无需改配置或 reload |
| 数据库 | 本轮部署无 SQL 变更；如需回退数据，使用 `tinynest_v2-20261216T022052Z.sql` 及其 `.sha256` |

## 6. 仍未验证（UNVERIFIED）

- **远端 CI**：本轮未核对远端流水线结果。
- **`go test -race`**：本机无 cgo/GCC，未执行。
- **登录后的真实账号界面冒烟**：未使用真实账号口令登录；信用卡收入入口的提交、资产页/对账弹窗中删除真实流水需用户实机确认。
- **PWA 旧 Service Worker 更新与 iPhone 实机**：未复测。
- **备份隔离恢复演练**：本轮无迁移/DDL，只验证了备份文件摘要、sidecar 与 baseline 标记；未做恢复至隔离库的逐项比对。

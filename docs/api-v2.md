# TinyNest V2 · API 契约

> 依据：`apps/api/internal/api/setup.go` 的 `Register` 路由注册、各 handler 实现与 `internal/api/*_test.go`。
> 当前注册 **105 条业务路由**（按「方法 + 路径」计，`TestRouteBudget` 实测 `Register wired 105 routes (budget 105)`）。`internal/server` 另注册 `/api/v1/healthz` 与 `/api/v1/readyz`。
> 信用卡还款计划与投资估值不是新路由，而是 `GET /accounts?include=credit_debt,investments` 的可选投影；`include` 接受空值、`credit_debt`、`investments` 或逗号组合。
> 账单邮箱、绑卡、预览、同步、只读对账、待补明细占位与账单明细补录共 13 条路由见 §11：其中 11 条只读账本、不写分录，只有 `POST /accounts/{id}/credit-statement-placeholder`（生成「待补明细」占位流水）与 `POST /accounts/{id}/statement-detail-import`（把银行明细里的消费行入账）会写入账本。

## 1. 通用约定

| 项 | 约定 |
| --- | --- |
| 前缀 | 全部业务接口位于 `/api/v1`；前端只请求同源相对路径 `/api/v1/*` |
| 传输 | JSON；响应 `Content-Type: application/json; charset=utf-8`，所有响应 `Cache-Control: no-store`、`X-Content-Type-Options: nosniff` |
| 金额 | 整数分（`*_minor`）；禁止 JSON 浮点；V2 不用 `currency` 做多币种，默认 `CNY` |
| 日期 | `occurred_on` 为 `YYYY-MM-DD`；业务日期按 Asia/Shanghai；时间戳字段为 RFC3339 UTC |
| 认证 | HttpOnly Cookie `tn_session`（SameSite=Lax，`Secure` 由 `TINYNEST_COOKIE_SECURE` 显式控制） |
| CSRF | 会话内的非 GET/HEAD 请求必须带 `X-CSRF-Token`，值来自 `POST /auth/session` 或 `GET /auth/me` 的 `csrf_token`。例外：公开端点（`/setup`、登录、注册、加入、`/auth/mail/*`）与 `DELETE /auth/session` 不要求 CSRF |
| 角色 | `admin`（管理员）/ `member`（成员）/ `viewer`（只读）。`viewer` 的写请求除登出、改自己资料、改自己密码外一律 403 |
| 错误结构 | `{"error":{"code":"...","message":"中文说明"}}`；不泄露 SQL、路径、堆栈或密钥 |
| 分页 | 仅 `GET /transactions` 使用 cursor 分页（`limit` 1–200，默认 50，返回 `next_cursor`） |
| 幂等 | 仅 `POST /transactions` 与 `POST /accounts/transfers` 读取 `Idempotency-Key`（详见 §13）；账单同步用唯一约束与配置版本去重 |
| 家庭隔离 | 所有财务查询在 SQL 层按 `household_id` 限定；跨家庭 ID 等同于不存在（404 / 业务 400），不返回他人数据 |
| 审计 | 记账、预算、账户、成员、邀请、审批、用户与邮件配置等写操作在业务事务内写 `audit_logs`；分类的新建/改名/排序不写审计，分类删除写审计；只读查询不写审计 |

### 1.1 错误码

| HTTP | code | 含义 |
| --- | --- | --- |
| 400 | `invalid_request` / `invalid_amount` / `unsupported_statement_card` | 请求格式或业务校验失败（含金额非正整数分、账单卡名缺少四位卡号尾号或银行不在支持范围） |
| 401 | `unauthorized` | 未登录、会话过期或口令错误 |
| 403 | `forbidden` / `setup_disabled` / `verification_required` | 角色不足、初始化入口关闭、需邮箱验证 |
| 404 | `not_found` | 家庭内不存在（含不属于本家庭的 ID） |
| 409 | `conflict` / `member_in_use` / `verification_failed` / `card_already_bound` | 已初始化、已被引用、已冲正、邮箱配置版本过期、重复验证失败、信用卡已绑定其他账单邮箱 |
| 429 | `rate_limited` / `mail_quota` / `email_daily_limit` | 登录/注册/邮件限流；`Retry-After` 仅在登录限流时返回 |
| 500 | `internal_error` | 未预期错误（通用中文文案） |
| 502 | `mail_test_failed` / `mailbox_test_failed` / `statement_preview_failed` / `statement_sync_failed` | SMTP 测试发送失败（旧配置保持生效）；账单邮箱连接或 IMAP 读取失败 |
| 503 | `mail_unavailable` | 邮件未启用、加密密钥缺失或账单邮箱授权码不可用 |

业务路由的实际状态码在 §2–§12 逐条标注；成功响应的常见状态码为 200 / 201 / 202 / 204。

## 2. 初始化与认证（9 条）

| 方法 | 路径 | 鉴权 | 请求 | 响应 | 失败 |
| --- | --- | --- | --- | --- | --- |
| POST | `/setup` | 一次性 `X-Setup-Token`（公开端点） | `household_name`、`username`（≥3）、`password`（≥8） | 201 `{household_id,user_id,status:"initialized"}`；同时写入默认分类 | 401 令牌无效、403 `setup_disabled`（未配置令牌或 `TINYNEST_SETUP_DISABLED=true`）、409 已初始化、400 |
| GET | `/auth/captcha` | 公开 | 无 | 200 `{id,image}`，PNG data URL | 429 |
| POST | `/auth/session` | 公开（验证码与密码） | `username`、`password`、`captcha{id,answer}` | 200 `{username,csrf_token,status:"ok"}` + `Set-Cookie: tn_session`（7 天） | 400 `captcha_invalid`、401、429 `rate_limited` / `account_locked` / `account_locked_today` |
| DELETE | `/auth/session` | 公开（读取 Cookie；无会话也返回成功） | 无 | 200 `{status:"logged_out"}`，存在会话时被吊销 | — |
| GET | `/auth/me` | 会话 | 无 | 200 `{member_id,member_name,user_id,household_id,username,csrf_token,role,email_verified,email?,avatar?,birthday?,payday?}` | 401 |
| PATCH | `/auth/me/profile` | 会话 | `name?`（1–50 字）、`avatar?`（≤8 字符或 64×64 JPEG data URL，Base64 ≤32 KiB）、`birthday?`（`YYYY-MM-DD`，1900-01-01 至业务今天）、`payday?`（1–31）、`email?`（只能与原值相同，改邮箱须走验证） | 200 `{status:"ok",updated:[字段名]}` | 400、401、403 CSRF |
| POST | `/auth/me/password` | 会话 | `current_password`、`new_password`（8–256）、`proof{challenge_id,code}` | 200 `{status:"ok"}`；撤销全部会话并排入安全通知邮件 | 400 `invalid_request` / `verification_failed`、409 |
| POST | `/auth/register` | 公开（注册限流） | `username`（3–40 位小写字母/数字/`._-`）、`password`（至少 8 字符）、`captcha{id,answer}` | 201 `{username,csrf_token,status:"ok"}` 并建立会话。带 `email` 和 `proof` 的旧版注册仍返回 202。 | 400、409 用户名已使用、429 |
| POST | `/auth/join` | 会话与 CSRF（已验证邮箱）；旧版待审批账号可用凭据 | `code`（邀请码）；旧版附 `username`、`password` | 202 `{status:"pending"}` | 400 邀请码无效/已用、401、403、409、429 |

说明：

- 图形验证码为 6 位数字，2 分钟内一次有效，绑定请求来源。答错或过期时获取新验证码。
- 同一账号连续 5 次密码错误触发一次锁定。上海时间同日第 1–4 次分别锁 5、10、15、20 分钟，第 5 次锁至次日零点。成功登录清零当前连续错误，保留当日锁定轮数。
- `POST /setup` 只在空库可用；令牌比较在固定长度 SHA-256 摘要上做常量时间比较。初始化后令牌不能再次创建管理员。
- 登录成功会清除该用户名的失败计数，但不清 IP 维度计数；失败限流返回 429 与 `Retry-After`。
- 错误凭据统一返回 401「用户名或密码错误」，不区分账号是否存在。

## 3. 邮箱与站点邮件（8 条）

| 方法 | 路径 | 鉴权 | 请求 | 响应 | 失败 |
| --- | --- | --- | --- | --- | --- |
| POST | `/auth/mail/challenge` | 公开 | `email`、`purpose`（`register` / `reset`） | 202 `{status:"accepted",challenge_id}`；`reset` 对未知邮箱同样返回 accepted | 400、429 `rate_limited` / `email_daily_limit` / `mail_quota`、503 `mail_unavailable` |
| POST | `/auth/mail/reset` | 公开 | `email`、`new_password`（12–256）、`proof` | 200 `{status:"ok"}`；修改口令、撤销全部会话、排入安全通知 | 400 `invalid_request` / `verification_failed` |
| GET | `/auth/me/mail` | 会话 | 无 | 200 `{email,verified,announcements,site_admin,mail_available}` | 401 |
| POST | `/auth/me/mail/preferences` | 会话 | `announcements`（布尔，邮件订阅偏好） | 200 `{status:"ok"}` | 400、401 |
| POST | `/auth/me/mail/challenge` | 会话 | `email`、`purpose`（`bind` / `old_email` / `password`）、`current_password` | 202 `{status:"accepted",challenge_id}` | 400 `invalid_request` / `email_unverified`、429、503 |
| POST | `/auth/me/mail/confirm` | 会话 | `email`、`current_password`、`proof`、`old_proof`（更换已验证邮箱时必填） | 200 `{status:"verified"}`；绑定/换绑邮箱并向旧邮箱发送安全通知 | 400 / 409 `verification_failed` |
| GET | `/site/mail` | 站点管理员 | 无 | 200 `{last_test:{result,at},config:{enabled,host,port,username,from,name,daily_limit,announcement_limit},password_configured,version,used_today,announcements_today,key_ready}` | 401、403 |
| POST | `/site/mail` | 站点管理员 | `config{...}`、`password`（空字符串=保留原密码）、`current_password`、`test_recipient`、`version` | 200 `{status:"smtp_accepted",version}`；测试通过后才保存 | 400、403、409 `conflict`（版本过期）、429、502 `mail_test_failed`、503 `mail_unavailable` |

说明：

- 验证码 10 分钟有效、60 秒可重发、最多尝试 5 次；同一收件邮箱每天最多 3 封投递尝试（按 Asia/Shanghai 零点重置）。
- 站点管理员由 `site_administrators` 表决定，普通家庭管理员无权配置 SMTP。
- 家庭公告发送能力在 V2 退役：不存在 `GET/POST /household/mail/announcements` 路由；保留的 `announcements` 字段只表示邮件订阅偏好。

## 4. 家庭与成员（9 条）

新账号登录后，`/auth/me` 返回空的 `household_id`。通过邮箱验证可启用密码找回，并可创建家庭或申请加入。审批通过后，会话下次请求即可获得家庭权限。

| 方法 | 路径 | 鉴权 | 请求 | 响应 | 失败 |
| --- | --- | --- | --- | --- | --- |
| POST | `/household/invitations` | 会话（`viewer` 写请求 403；`bind_existing` 需 admin） | 普通邀请：`member_id` 与 `member_name` 二选一、`username` 可空（指定登录名）；已有账号绑定：`bind_existing:true` + `member_id` + `username` | 201 `{code}`（明文邀请码只返回一次，落库保存哈希）；绑定成功 200 `{status:"bound",member_id,username}` | 400、403、404 档案已绑定/不可用、409 已有账号或成员已绑定 |
| GET | `/household/current` | 会话 | 无 | 200 `{id,name,currency,timezone}` | 401、403、404 |
| POST | `/household/current` | 会话与 CSRF（已验证邮箱且未加入家庭） | `name`（最多 100 字） | 201 `{household_id}`，创建者为家庭管理员 | 400、401、403、409 |
| PATCH | `/household/current` | 家庭管理员与 CSRF | `id`、`name`（去除首尾空白后 1–100 字） | 200 `{id,name}` | 400、401、403、409 当前家庭已变化 |
| DELETE | `/household/current?id={id}` | 家庭管理员与 CSRF | 当前家庭 ID | 200 `{status:"archived"}`，保留历史账本，解绑成员并撤销未决邀请 | 401、403、409 当前家庭已变化 |
| GET | `/household/members` | 会话 | 无 | 200 `{items:[{id,name,status,bound,user_id?,username?,role?,user_status?}],total}`（排除已删除；`bound` 表示已绑定登录账号，`user_status` 为绑定账号状态） | 401 |
| POST | `/household/members` | 会话 | `name`（1–100 字） | 201 `{id,name,status:"active"}` | 400 |
| DELETE | `/household/members/{id}` | 会话 | 无 | 200 `{id,status:"deleted"}`（软删除） | 404、409 `member_in_use`（已绑定登录、被邀请或被账务引用） |
| POST | `/household/members/current` | 会话 | 空对象 `{}` 即可 | 200 `{id,name,status}`；缺失时自动创建并绑定当前用户 | 401 |

说明：邀请默认 48 小时有效；审批通过后为申请人创建 `member` 账号并绑定成员档案。邀请接口在路由层只限制 `viewer` 写操作；`bind_existing` 变体仅管理员可用，用于把本家庭已有账号绑定到未绑定成员，并撤销该成员的未决邀请。

## 5. 管理员（11 条，均需 `role=admin`）

| 方法 | 路径 | 请求 | 响应 | 失败 |
| --- | --- | --- | --- | --- |
| GET | `/admin/invitations` | 无 | 200 `{items:[{id,member_name,target_username,expires_at}]}`（`id` 为邀请令牌哈希） | 401、403 |
| DELETE | `/admin/invitations/{id}` | 无 | 204 无响应体；同时使未决申请失效 | 403、404 |
| GET | `/admin/join-applications` | 无 | 200 `{items:[{id,username,member_name}]}` | 403 |
| POST | `/admin/join-applications/{id}` | `approve`（布尔，必填） | 200 `{status:"decided"}`；同意时创建账号并绑定成员 | 400、403、409 已处理/过期/已绑定 |
| GET | `/admin/users` | 无 | 200 `{items:[{id,username,role,status,member_name?,email?,avatar?,birthday?,payday?}]}` | 403 |
| PATCH | `/admin/users/{id}/role` | `role`（`admin` / `member` / `viewer`） | 200 `{id,role}`；可修改本家庭其他启用账号的角色，角色对已有会话立即生效 | 400、403（不能修改自己的角色）、404、409 `last_admin`（并发降级时保底，不能没有管理员） |
| POST | `/admin/users/{id}/disable` | 无 | 200 `{id,status:"disabled"}`；撤销该用户全部会话 | 403、404 |
| PATCH | `/admin/users/{id}/profile` | 同 §2 资料字段（目标仅限本家庭 `member` / `viewer`） | 200 `{status:"ok",updated:[...]}` | 400、403、404 |
| POST | `/admin/users/{id}/password` | 无（不读取请求体） | **固定 403** `{code:"verification_required"}`：管理员不能重置密码，成员须走邮箱找回 | 403 |
| DELETE | `/admin/users/{id}` | 无 | 200 `{id,status:"deleted"}`；删除会话、成员绑定与邮件身份，保留成员档案与历史账务 | 403、404（管理员账号不可删除） |
| GET | `/admin/audit-logs` | 查询 `limit`（1–100，默认 50） | 200 `{items:[{id,actor,action,entity,entity_id,created_at}]}`（不含 payload） | 400、403 |

## 6. 分类（4 条）

鉴权：会话；`viewer` 只允许 GET，写请求 403。

| 方法 | 路径 | 请求 | 响应 | 失败 |
| --- | --- | --- | --- | --- |
| GET | `/categories` | 查询 `kind?`（`expense` / `income`） | 200 `{items:[{id,kind,name,emoji,color,sort,active}]}`，按 `kind,sort,name,id`；包含已停用（`active=0`），排除已删除（`active=-1`） | 400 |
| POST | `/categories` | `kind`（`expense` / `income`）、`name`（1–50 字）、`emoji`（图标键或 emoji，≤16 字符且无控制字符，可空）、`color?`（`1`–`8` 调色板键或空）、`sort?` | 201 `{id,kind,name,emoji,color,sort,active:1}` | 400 |
| PATCH | `/categories/{id}` | `name?` / `emoji?` / `color?` / `sort?` / `active?`（至少一项） | 200 `{id}` | 400、404 |
| DELETE | `/categories/{id}` | 无 | 200 `{id,status:"deleted"}`；软删除（`active=-1`），历史分录仍可解析分类 | 404 |

说明：分类为**单层**，每笔流水只有一个 `category_id`；改分类名不会回写历史流水，历史流水只保存 `category_id`。

## 7. 账户（7 条）

鉴权：会话；`viewer` 只允许 GET。

| 方法 | 路径 | 请求 | 响应 | 失败 |
| --- | --- | --- | --- | --- |
| GET | `/accounts` | 查询 `include?`（空、`credit_debt`、`investments` 或逗号组合） | 200 `{items:[{id,kind,subtype,name,owner_member_id,status,note,statement_day,due_day,balance_minor}], credit_debt?, investments?}`（排除 `status=deleted`；逐账户由分录重建余额；`credit_debt` 追加还款计划投影；`investments` 追加只读估值快照） | 400（`include` 非法）、401 |
| POST | `/accounts` | `kind`（`cash` / `credit`）、`name`（1–100 字）、`subtype?`、`owner_member_id?`、`note?`、`opening_minor?`（≥0）、`statement_day?` / `due_day?`（1–31，仅 `credit`，必须同时提供） | 201 `{id,name,kind,ledger_code,opening_minor,balance_minor,statement_day,due_day}`；创建时同步写 `ledger_accounts`，期初余额写分录 | 400 `invalid_request` / `invalid_amount` |
| GET | `/accounts/{id}` | 无 | 200 `{id,kind,subtype,name,owner_member_id,status,note,statement_day,due_day,ledger_code,balance_minor}` | 404 |
| PATCH | `/accounts/{id}` | `name?` / `subtype?` / `owner_member_id?` / `note?` / `status?`（`active` / `disabled`）/ `statement_day?` / `due_day?`（1–31 或显式 `null`；合并后两字段必须同时有值或同时为空，仅 `credit`） | 200 `{id}` | 400、404 |
| DELETE | `/accounts/{id}` | 无 | 200 `{id,status:"deleted"}`；软删除，历史分录与余额保留 | 404 |
| GET | `/accounts/{id}/journal` | 可选 `limit`（1–100，默认 100）、`cursor` | 200 `{items:[{id,occurred_on,kind,reversal_of,change_minor,note?}],limit,next_cursor,total_pages}`；`change_minor` 正数=借方净增 | 400 无效游标或页大小、404 |
| PATCH | `/accounts/{id}` | 启用中的现金账户，单独提交 `balance_adjustment`，含 `expected_minor` 原余额、`balance_minor` 实际余额、`note?`；可选 `Idempotency-Key` | 201 `{balance_minor,change_minor,entry_id}`；余额相同或幂等重放返回 200 | 400 无效金额或账户类型、404 账户不存在、409 `balance_changed` |
| POST | `/accounts/transfers` | `from_account_id`、`to_account_id`、`amount_minor`（>0）、`occurred_on`、`note?`；可选 `Idempotency-Key` | 201 `{id,entry_id,status:"posted"}`；重复幂等键返回 200 `{id,status:"posted",replayed:true}` | 400 `invalid_amount` / `invalid_request`（同账户、信用卡作为转出账户被拒）、500 |

`credit_debt.cash_flow` 返回起止日期 `start_on` / `end_on`、按现金账户和日期汇总的净变动 `history`（首日合并更早分录），以及今天至预测期末的未还款项 `dues`（含成员归属和未出账标记）。预测期末取有效用户下下次发薪日与最新未出账单到期日的最晚日期。

`paydays` 按日期返回当前用户从今天起的两次发薪日，包含当天。图表标记这两个日期，缺口按今天至对应发薪日（含两端）的最低预计余额分别计算。发薪日依次取个人配置、已入账工资的常见日期、每月 10 日，短月按月末截断。金额均为整数分。

### 投资研究浏览器通知

- `GET /api/v1/investment-alerts` 返回当前账号的浏览器订阅 ID 和源服务 VAPID 公钥。未开放的登录账号返回 `available: false`。
- `POST /api/v1/investment-alerts/{action}` 使用当前会话及 CSRF 令牌。`subscribe` 接收 Web Push `endpoint` 和 `keys`，返回当前浏览器订阅 `id`。`test` 和 `disable` 接收当前账号的订阅 `id`。`accepted: true` 表示推送服务接受测试。
- `GET /api/v1/investment-alerts/review?scan=<批次ID>` 将有权限的会话重定向至源站建议页。源站独立校验其登录状态。


说明：`cash -> cash` 为普通转账（净资产不变）；`cash -> credit` 按**信用卡还款**入账（借贷记 `2010` / 贷 `1010`，不重复计支出）；`credit -> cash` 被拒绝。

`statement_day` 是账单截止日（日），`due_day` 是每月还款日（日）。账单周期起点由上一账单截止日次日推导；还款日取严格晚于账单截止日的第一个 `due_day`，跨月自动顺延。两列均可空；空表示「未配置」，不参与发薪日前现金计算。修改配置不会改写历史分录或账单，只会让派生计划按当前配置重算。

### 7.1 信用卡还款计划投影

`GET /accounts?include=credit_debt` 追加只读字段。所有金额为整数分；没有发薪日或没有任何已配置卡时，汇总金额为 `null`（不是 0）。单张未配置卡的 `cash_needed_minor` 为 `null`，但其欠款仍计入 `total_debt_minor`。

| 字段 | 说明 |
| --- | --- |
| `today` | 当前 Asia/Shanghai 业务日 |
| `payday` / `next_payday` / `days_until_payday` | 当前用户 `users.payday`、严格晚于今天的下一个发薪日、相差天数；未设置时为 `null` |
| `complete` | 发薪日已设置且所有信用卡都配置了账单日/还款日 |
| `unconfigured_cards` | 未配置的信用卡数量 |
| `cash_available_minor` | 启用中现金账户截至今天的余额合计 |
| `cash_needed_minor` | 到期日 ≤ 下次发薪日的未还金额合计（含逾期）；无发薪日或没有任何已配置卡时为 `null` |
| `cash_gap_minor` | `max(0, cash_needed_minor − cash_available_minor)`；无发薪日或没有任何已配置卡时为 `null` |
| `total_debt_minor` | 所有信用卡未还金额合计（含未出账与逾期，不含溢缴款） |
| `overdue_minor` / `unbilled_minor` | 已配置卡的逾期 / 未出账金额合计 |
| `cards[]` | 未删除信用卡列表；字段见下 |

每张卡字段：`account_id`、`name`、`status`、`configured`、`statement_day`、`due_day`、`total_debt_minor`、`unbilled_minor`、`overdue_minor`、`credit_balance_minor`、`cash_needed_minor`、`next_due_on`、`next_due_minor`、`next_due_period_start_on`、`next_due_period_end_on`、`current_cycle`（`{start_on,end_on,due_on}` 或 `null`）。

- 还款按到期日从早到晚 FIFO 冲抵；还款多于欠款形成 `credit_balance_minor` 溢缴款。
- 期初欠款视为在账户创建时已出账，按创建日之前最近的账单截止日归期。
- 已冲正/已删除/已更正的旧流水不计入；统计从 `journal_lines` + 当前有效 `transactions` 派生，不写分录、不缓存。

### 7.2 证券/理财估值投影

`GET /accounts?include=investments` 追加 `investments` 对象。它是 pfm 导入的只读快照，不写分录、不参与转账；`accounts.items` 仍只含 `cash` / `credit`。

理财持仓可包含 `annual_returns: [{on, bp}]`。按上海业务日返回最近 90 天实际存在的 PFM 30 日年化观测值，以日期升序排列，整数基点。观测值由迁移 015 的 `investment_annual_returns` 表记录，由后端运维定时任务按持仓与日期同步。缺失观测时省略该字段。

顶层字段：`total_cost_minor`、`total_holdings_value_minor`、`total_cash_minor`、`total_market_value_minor`（= 持仓 + 现金）、`total_unrealized_pnl_minor`、`total_dividends_minor`、`total_return_minor`（= 未实现 + 股息）、`total_return_bp`、`total_dividend_yield_bp`、`holding_count`、`account_count`。

`accounts[]`：`id`、`kind`（`security` / `wealth`）、`name`、`institution`、`owner_member_id`、`owner_name`、`cash_minor`、`holdings_value_minor`、`market_value_minor`、`cost_minor`、`unrealized_pnl_minor`、`dividends_minor`、`return_minor`、`return_bp`、`dividend_yield_bp`、`holding_count`、`holdings[]`。

`holdings[]`：`id`、`symbol`、`name`、`asset_class`、`asset_label`、`quantity_micros`、`price_micros`、`cost_minor`、`market_value_minor`、`unrealized_pnl_minor`、`return_bp`、`dividends_minor`、`total_return_minor`、`total_return_bp`、`dividend_yield_bp`、`last_trade_on?`、`last_trade_pnl_minor`、`last_trade_return_bp`、`weight_bp`。

另返回 `by_owner[]`、`by_kind[]`、`by_asset_class[]`（含 `share_bp`/`weight_bp`）与按累计收益排序的 `top_holdings[]`。收益率均为基点，分母为对应成本；`last_trade_on` 来自 pfm 最近一次交易快照，不是完整买卖流水。

### 7.3 股票行情与研究数据

`GET /api/v1/stock-market?source=<URL 编码后的公开数据源>` 需要登录。接口只读取固定白名单中的行情、日线、财务分红、指数估值及政策新闻路径。成功返回二进制数据供页面按来源解析，响应使用 `Cache-Control: no-store`。URL 校验失败返回 400 `invalid_market_source`，繁忙返回 429 `market_busy`，上游请求失败返回 502 `market_unavailable`。

同一已登录接口也支持 `GET /api/v1/stock-market?research_symbol=sh600036`，返回公共研究信号 JSON。快照包含策略版本、证据、复核日期和研究用途标记。数据缺失或服务不可用返回 503 `research_unavailable`，响应不缓存。

## 8. 流水（6 条）

鉴权：会话；`viewer` 只允许 GET。

| 方法 | 路径 | 请求 | 响应 | 失败 |
| --- | --- | --- | --- | --- |
| GET | `/transactions` | 查询 `from?`、`to?`（`YYYY-MM-DD`，含边界）、`type?`（`expense` / `income` / `transfer`）、`category_id?`、`account_id?`（匹配转出或转入）、`q?`（备注/分类名服务端 LIKE）、`cursor?`、`limit?`（1–200，默认 50） | 200 `{items:[流水行],next_cursor: string\|null}`；按 `occurred_on DESC, created_at DESC, id DESC` | 400 参数非法或游标无效 |
| POST | `/transactions` | `type`、`amount_minor`（>0）、`occurred_on`、`category_id?`、`account_id?`、`to_account_id?`、`member_id?`、`note?`；可选 `Idempotency-Key` | 201 `{id,entry_id,status:"posted"}`；幂等重放 200 `{id,status:"posted",replayed:true}` | 400 `invalid_amount` / `invalid_request`（分类方向不匹配、账户停用等） |
| GET | `/transactions/{id}` | 无 | 200 流水行 + `journal_lines:[{account,debit_minor,credit_minor}]` | 404 |
| PATCH | `/transactions/{id}` | 部分字段：`amount_minor?`、`occurred_on?`、`category_id?`、`account_id?`、`to_account_id?`、`member_id?`、`note?`；`type` 若传入必须与原值相同 | 200 `{id,replaces,entry_id,status:"posted"}`：原流水冲正并生成新流水；被 `statement_details` 引用的明细登记 `transaction_id` 改指向新流水 | 400（含「更正不支持修改流水类型」）、404、409 `conflict`（已冲正） |
| DELETE | `/transactions/{id}` | 无 | 200 `{id,status:"reversed"}`：只写冲正分录，不物理删除；同事务移除引用该流水的 `statement_details` 登记（占位关联保留） | 404、409（重复删除） |
| GET | `/transaction-tags` | `q?`，按子串搜索标签 | 200 `{items:[{tag,count}]}`，仅查当前家庭已入账的有效流水，按出现笔数降序返回前 8 个 | 400 |

标签随备注保存为 `#标签`，兼容历史备注中的全角井号。相同流水内同一标签只计一次，大小写合并。

流水行字段：

| 字段 | 说明 |
| --- | --- |
| `id` | 流水 ID（`tx_` 前缀） |
| `type` | `expense` / `income` / `transfer` |
| `amount_minor` | 正整数分 |
| `currency` | V2 固定 `CNY` |
| `occurred_on` | 业务日期 `YYYY-MM-DD` |
| `category_id` / `category_name` / `category_emoji` / `category_color` | 支出/收入分类与调色板键；转账为 `null` |
| `account_id` / `account_name` | 转出账户或支出/收入账户 |
| `to_account_id` / `to_account_name` | 转入账户；非转账为 `null` |
| `member_id` / `note` | 可空 |
| `status` | `posted` / `reversed` |
| `entry_id` / `created_at` | 对应分录 ID 与创建时间（UTC RFC3339） |

说明：`type=income` 的 `account_id` 可为现金或信用卡账户；记入信用卡时生成借 `2010:<信用卡>` / 贷 `4010:<分类>` 的分录，减少该卡负债与当期应还，不计入现金余额，仍计入收入统计。`type=transfer` 时若 `to_account_id` 是 `credit` 账户，按**信用卡还款**入账（见 [账务规则](accounting-rules-v2.md) §3 规则 5），因此转账列表里会同时出现普通账户互转与还款流水。

## 9. 统计（6 条）

统计一律由 `journal_lines` 派生，家庭范围在 SQL 内限定；转账与信用卡还款不计入收支。

| 方法 | 路径 | 请求 | 响应 | 失败 |
| --- | --- | --- | --- | --- |
| GET | `/stats/summary` | 查询 `from?`、`to?`；缺省为本业务月首日至今天 | 200 `{from,to,income_minor,expense_minor,balance_minor}`；`balance = income − expense` | 400（日期非法或 `from > to`） |
| GET | `/stats/categories` | 查询 `from?`、`to?`、`kind?`（默认 `expense`） | 200 `{from,to,kind,items:[{category_id,name,emoji,color,amount_minor,share_bp}]}`；按金额降序，净额为零的分类不返回 | 400 |
| GET | `/stats/daily` | 查询 `month?`（`YYYY-MM`，默认当前业务月） | 200 `{month,days:[{day,expense_minor,income_minor}]}`，按日升序，仅返回有净额的日子 | 400 |
| GET | `/stats/monthly` | 查询 `to?`（`YYYY-MM`，默认当前业务月）、`months?`（1–120，默认 6） | 200 `{months:[{month,income_minor,expense_minor}]}`，含无数据月份（补 0） | 400 |
| GET | `/stats/spending-structure` | 查询 `month=YYYY-MM` 或 `year=YYYY`，缺省为本月 | 200 `{current:{from,to},prior:{from,to},items:[{id,name,group,current_minor,prior_minor}],current_placeholder_minor,prior_placeholder_minor}` | 400 |
| PUT | `/stats/spending-structure/categories/{id}` | `{group}`，可选 `essential`、`lifestyle`、`growth`、`family`、`unassigned`、`excluded`（整类不计入消费） | 200 `{id,group}` | 400/404 |

消费结构从家庭分录汇总整数分。本期未结束时按上海业务日期与去年同月同日对齐，遇到去年无对应日时取月末。两期共用当前分类分组映射。分类项可带 `tags:[{tag,count}]`，统计两期内计入报表的有效流水，按出现笔数降序。信用卡待补明细占位及其冲正只进入占位汇总，补录的已入账消费按交易日期进入同比。提前还贷、契税和投资交易等可识别的特殊支出及其冲正在本报表中排除。家庭也可将专用支出分类设置为 `excluded`。

口径定义见 [V2 账务规则](accounting-rules-v2.md) §6：收入科目 `4010:%`（贷−借），支出科目 `5010:%`（借−贷），分类 ID 为 `SUBSTR(account_code, 6)`；`share_bp` 为金额占同口径合计的万分比整数（向下取整）。

## 10. 预算（5 条）

| 方法 | 路径 | 请求 | 响应 | 失败 |
| --- | --- | --- | --- | --- |
| GET | `/budgets/{month}` | 路径 `month` 为 `YYYY-MM` | 200 `{month,amount_minor:number\|null,spent_minor}`；未设置时 `amount_minor` 为 `null`（不是 0） | 400 |
| PUT | `/budgets/{month}` | `amount_minor`（≥0 整数分） | 200 `{month,amount_minor,spent_minor}`；按 `(household_id,month)` 覆盖写入并写审计 | 400、500 |

`spent_minor` 为该月支出科目净额（借−贷），与账单页预算进度使用同一口径。

| 方法 | 路径 | 请求 | 成功 |
| --- | --- | --- | --- |
| GET | `/project-budgets` | 无 | `{items:[{id,name,amount_minor,spent_minor}]}` |
| POST | `/project-budgets` | `name`、`amount_minor`（正整数分） | `{id}` |
| PUT | `/project-budgets/{id}` | `name`、`amount_minor`（正整数分） | `{id}` |

支出可通过 `budget_id` 关联一个家庭内项目。更正时省略该字段保留关联，传空字符串清除关联。仅提交 `budget_id` 时只更新关联和审计记录。项目实际支出按关联的有效分录跨月累计，同时仍计入发生当月的月度预算。

## 11. 信用卡账单邮箱、对账、待补明细占位与明细补录（13 条）

鉴权：会话，且当前用户 `role` ∈ `admin` / `member`（`viewer` 与已被降级的账号在写路径上返回 403 `forbidden`；邮箱类路径给出「当前账号不能修改此邮箱配置」，其余写路径由中间件统一给出「只读账号不能修改家庭账本」）。除 `POST /accounts/{id}/credit-statement-placeholder` 与两条 `statement-detail-*`（三者只读已落库的账单与浏览器上传的明细，不访问邮箱，忽略 `provider`）外，本节路径都接受查询参数 `provider`，取值 `qq`（默认，含空值）或 `163`，其他值 400 `invalid_request`「请选择 QQ 或 163 邮箱」。

邮箱配置按 `(household_id, user_id, provider)` 隔离，`version` 是乐观锁：读取返回当前版本，写入必须回传同一版本，成功后自增。授权码以 AES-GCM 密文存 `auth_code_cipher`（密钥来自 `TINYNEST_MAIL_KEY_FILE`），响应只回显掩码邮箱，**任何接口都不返回明文邮箱或授权码**；IMAP 全程只读（不删信、不改旗标）。

| 方法 | 路径 | 请求 | 响应 | 失败 |
| --- | --- | --- | --- | --- |
| GET | `/credit-statement-mailbox` | 查询 `provider?` | 200 `{provider,enabled,masked_email?,version,key_ready}`（未配置时 `enabled:false`、`version:0`、无 `masked_email`；`key_ready` 表示 32 字节密钥就绪） | 400、401 |
| PUT | `/credit-statement-mailbox` | `email`、`auth_code`、`version`（必填，≥0；0 表示首次创建）；请求体上限 2 KiB | 200 同上，`version` 为 `旧值+1`；**先用凭据试连 IMAP 成功才落库**；邮箱地址变更时删除该邮箱在本服务商下的全部绑卡 | 400 `invalid_request`（地址与服务商域名不一致）、409 `conflict`（版本过期）、403、429 `rate_limited`、502 `mailbox_test_failed`、503 `mail_unavailable`（密钥未配置/不可用） |
| DELETE | `/credit-statement-mailbox` | `version`（必填，≥0）；请求体上限 256 B | 200 同上，`enabled:false`、`version` 为 `旧值+1`（清空密文而非删除行，保留版本单调性） | 400、401、403、409、503 |
| POST | `/credit-statement-mailbox/test` | 未保存测试：`email`、`auth_code`；已保存测试：仅 `version`（≥1，此时 `email`/`auth_code` 必须为空） | 200 `{status:"connected"}`（仅证明能列出 INBOX，不读取任何邮件正文） | 400、409、429（按用户 + IP 限流，失败计数会延长冷却）、502 `mailbox_test_failed`、503 `mail_unavailable` |
| GET | `/credit-statement-mailbox/cards` | 查询 `provider?` | 200 `{items:[{id,name,status,bound,taken}]}`，本家庭 `kind=credit` 且（`active`，或 `disabled` 但仍绑定给当前用户与本服务商）；`bound` 属于当前用户+服务商，`taken` 属于他人 | 400、401 |
| PUT | `/accounts/{id}/credit-statement-binding` | 查询 `provider?`、`version`（必填 ≥1，须等于当前邮箱配置版本）；无请求体 | 204 无响应体；写审计 `bind_statement_card` | 400 `invalid_request`（缺版本或卡非 `active`）、404 `not_found`、409 `card_already_bound` / `conflict`、403、503 |
| DELETE | `/accounts/{id}/credit-statement-binding` | 同上 | 204 无响应体（重复解绑幂等）；写审计 `unbind_statement_card`；被他人绑定视为 404 | 400、404、409 `conflict`、403、503 |
| POST | `/accounts/{id}/credit-statement-preview` | 查询 `provider?`、`version`（必填 ≥1） | 200 `{items:[{received_on?,statement_on?,due_on?,amount_due_minor?,needs_review?}],since:"YYYY-MM-DD"}`，`since` 为业务今天前 30 天；只读 IMAP 搜索并把解析结果**只回显、不落库** | 400 `unsupported_statement_card`、404（该卡未绑定给当前邮箱）、409、429 `rate_limited`、502 `statement_preview_failed`、503 |
| POST | `/accounts/{id}/credit-statement-sync` | 同上，`since` 为业务今天前 45 天 | 200 `{since,created,linked,conflicts,needs_review,items:[{statement_on,due_on,result}]}`，`result` ∈ `created`/`linked`/`conflict`/`needs_review` | 同预览 |
| GET | `/credit-statements` | 无 | 200 `{items:[{id,account_id,account_name,period_start_on,period_end_on,due_on,currency,amount_due_minor,status,review_reason,source_count,ledger_charge_minor,difference_minor,placeholder_transaction_id,placeholder_state}]}`，按 `period_end_on` 降序；`ledger_charge_minor`/`difference_minor` 在无账期起点时为 `null`；`placeholder_transaction_id` 在无占位时为 `null`，`placeholder_state` ∈ `''`（无占位）/ `awaiting_detail`（占位仍有效）/ `reversed`（占位已被冲正） | 401 |
| POST | `/accounts/{id}/credit-statement-placeholder` | `statement_id`（必填，非空） | 201 `{transaction_id,statement_id,account_id,account_name,amount_minor,currency:"CNY",occurred_on,due_on,period_start_on,period_end_on,category_id,category_name:"待补明细"}`；`occurred_on == due_on`，`period_start_on` 可为 `null`；同一事务内写 `transactions` + 配平分录 + `statement_placeholders` 关联 + 审计 `create_statement_placeholder`（`entity="transaction"`，payload 含 `statement_id`/`amount_minor`/`due_on`） | 400 `invalid_request`、401、403 `forbidden`（`viewer`）、404 `not_found`（卡不存在/已停用/非 `credit`，或该 `statement_id` 不属于本家庭这张卡）、409 `cycle_not_closed` / `amount_unknown` / `due_date_unknown` / `cycle_already_recorded` / `placeholder_exists` / `placeholder_reversed` |
| POST | `/accounts/{id}/statement-detail-preview` | `rows`（银行明细的原始单元格，1–3000 行）、`card_tail`（必填，归一化后取末 4 位）、`statement_id?`；请求体上限 1 MiB | 200 `{account_id,statement_id,counts:{rows,charges,refunds,payments,fees,review,held,matched,missing,skipped},charge_minor,missing_minor,items:[…],placeholder?}`；`items` 每行 `{row_no,seq,txn_on,post_on,description,card_tail,currency,amount_minor,kind,state,reason,already_imported,transaction_id}`；**只分析不落库**，不访问邮箱 | 400 `invalid_request` / `too_many_rows`、401、403、404 `not_found`（卡非本家庭的 `active` 信用卡，或 `statement_id` 不属于本卡） |
| POST | `/accounts/{id}/statement-detail-import` | 同上（预览与入账共用同一批行与同一套判定） | 200 在预览字段之上追加 `created`、`matched`、`held`、`skipped`、`amount_minor`、`transactions[]`、`replayed`；`amount_minor` **只计本次真正入账的行**；每笔为分类「账单补录」的信用卡支出（`occurred_on` = 银行交易日期）；同一事务内写 `transactions` + 配平分录 + `statement_details` 逐行登记 + `card_statement_sources`（`kind='xls'`）+ 审计 `import_statement_details` | 同预览，另有 409 `placeholder_not_reversed`（该账期仍有未冲正的待补明细占位，响应带 `placeholder` 对象） |

约束与口径：

- 卡片识别：`credit` 账户名须同时命中支持的银行（浦发 `spdb`、中信 `citic`）且以 `（1234）`/`(1234)` 结尾，否则 400 `unsupported_statement_card`；命中多家用 `&&` 互斥判定，两家都提到即视为不支持。
- 绑定的读取门槛：卡 `kind='credit' AND status='active'`，绑定行 `(household_id, account_id)` 唯一（一卡一邮箱一服务商），且绑定人的 `users.status='active'` 且 `role IN ('admin','member')`；不满足即 404，绝不跨家庭或跨用户读取。
- 网络访问前的全部校验（绑定、卡名、配置版本、解密授权码）在 `prepareStatementRead` 内完成；预览、同步与连接测试共用容量为 4 的并发闸 `mailboxProbeSlots`，超出一律 429。
- 读取之后、报告之前会**重新校验**邮箱版本与卡名（`readStatementMails`）：期间禁用邮箱（版本自增）或改名都会得到 409 `conflict`，不返回可能被错配的结果。
- 落库只写 `card_statements` / `card_statement_sources`（见 [数据模型](er-v2.md) §6.4），不写 `transactions` / `journal_entries`，也不被还款计划读取。同一 `(household_id, account_id, period_end_on)` 已存在时**保留首次记录的金额**，只有金额不一致才在 `review_reason=''` 时写入「银行账单金额与已记录金额不一致，请核对」并计为 `conflict`。
- 来源幂等：`digest = SHA-256("email", provider, user_id, IMAP UID, account_id, statement_on, due_on, 卡尾号, amount_due, "CNY")`，配合 `UNIQUE(household_id, digest)`；同一封邮件重放只增加不重复，且不新增审计。
- 审计只在 `created + conflicts > 0` 时写一条 `sync_card_statement`（`entity="card_statement"`，`entity_id` 为卡账户 ID，payload 含三种计数）。
- `ledger_charge_minor` 由同一账期内该卡的**有效**支出与信用卡收入分录净额聚合：支出按 `biz_type='expense'` 且 `t.type='expense'` 计正，信用卡收入按 `biz_type='income'` 且 `t.type='income'` 计负（`e.status='posted' AND e.reversal_of IS NULL`、`t.status='posted'`，窗口 `occurred_on` ∈ `[period_start_on, period_end_on]`），`difference_minor = amount_due_minor − ledger_charge_minor`；两者仅作只读比对，任何非零差额都不触发自动过账。占位流水记在还款截止日、落在该窗口**之外**，因此生成占位后 `ledger_charge_minor` 不变、差额仍显示「明细未补」——占位解决的是现金流占位，不是对账差额。

### 11.1 待补明细占位

`GET /credit-statements` 返回 `email_source`，表示该账单有邮件来源。消息中心用账单 ID 去重，并链接到信用卡债务中的指定账单。账单对账状态按读取时的有效流水计算，排除占位支出。账期完整、差额为零、无来源冲突且无待冲正占位时返回 `reconciled`，表示银行应还与同账期消费合计一致。其余账单返回 `pending_review`。用户可以打开该账期补录、上传或更正流水。

银行已报的当期应还可先记成一笔信用卡支出。使用单层分类「待补明细」（`code=pending`，`cat_<householdID>_pending`），业务日期为还款截止日，备注写明账期、金额与「明细补录后请冲正本笔」。

启用 `TINYNEST_AUTO_CREDIT_STATEMENTS=true` 后，后台启动时及每小时使用现有绑定只读同步 QQ 或 163 邮箱。自动占位限于最新且尚未超过还款截止日的已出人民币账单，须确认账期、银行金额与截止日。存在当期消费、卡上已有余额、出账后已有还款、账单信息冲突或该账单曾生成占位时，保留账单供对账。流水与分录、账单关联及审计原子写入，审计记录标明后台来源。手动同步接口仍只同步账单。

手动占位接口契约：

- **只接受 `statement_id`**：金额、账期、截止日全部取自已落库的 `card_statements` 行，客户端不能提交金额；`statement_id` 不属于本家庭这张卡时按 404 处理，不泄露他人数据。分类行由事务内 `placeholderCategory()` 确保存在（缺失则按 `kind='expense'` 追加排序插入，已被软删除则重新激活），不新增迁移种子。
- 拒绝条件（均 409，`message` 即界面文案）：`cycle_not_closed`（`period_end_on` 晚于业务今天，账期没结束就没有应还）、`amount_unknown`（银行未报金额或 ≤0）、`due_date_unknown`（银行未报截止日且账户未配 `due_day`，或日期无法解析）、`cycle_already_recorded`（该账期已有有效支出净额，重复占位会双计）。银行未报截止日但账户配了还款日时，按账期结束日 + `dueAfter()` 推算截止日。
- 幂等：`PRIMARY KEY(household_id, statement_id)` + 幂等键 `statement-placeholder:<statement_id>`。已挂占位再请求返回 409 `placeholder_exists`（响应带 `transaction_id`）；占位已被冲正则返回 409 `placeholder_reversed`。事务内会**重新检查**关联与账期净额，因此并发同步或重复点击不会双计；唯一键冲突回滚后重读关联再回 409，而不是 500。
- 一次性写入：`transactions` 行、配平分录（`journal_entries` / `journal_lines`）、`statement_placeholders` 关联、审计日志在同一 `WithTx` 内完成，任一失败整体回滚。
- 冲正方式：走标准 `DELETE /transactions/{id}`，冲正分录沿用原业务日期。关联行保留以便显示「已冲正」并阻止重复占位。上传并确认入账前，先冲正该账期的待补明细。
- 与还款计划的关系：计划把这笔占位按 `statement_placeholders` 里的**银行账期**归入对应账期（而不是 `occurred_on` 所在的下一期），因此逾期未还会显示为 `overdue`、待还合计包含该金额；被冲正的占位不再计入。

### 11.2 账单明细补录

银行明细文件由浏览器读成单元格矩阵后原样提交，**语义判定全部在服务端完成**：界面不提交金额，服务端也不相信界面带来的分类。契约要点：

- **列序与容错**：按浦发版式取前 7 列（交易日期 / 记账日期 / 交易摘要 / 卡号末四位 / 卡片类型 / 交易币种 / 交易金额）。表头行（含「日期」「摘要」）与全空行跳过，既不计入也不登记。日期接受 `20261020`、`2026-10-20`、`2026/10/20`、`2026.10.20`；金额接受千分位（半/全角）、空格、`￥`/`¥`、会计式的尾负号与括号，一律经 `money.ParseYuan` 转成整数分，不使用浮点。单元格若是数字/布尔（XLSX 原始类型），先按原文本化再解析。
- **冻结四类口径**（2026-11-26 用户确认，见 [账务规则](accounting-rules-v2.md)）：`kind` ∈ `charge` 消费 / `refund` 退款 / `payment` 还款或转入 / `fee` 费用利息 / `review` 未识别，判定只看银行摘要词表。**只有 `charge` 且账本没有对应流水的行会入账**，其余四类只登记状态与原因。
- 判为 `review` 并写明原因的情形：卡号末四位与提交的 `card_tail` 不符、金额无法解析、币种不是人民币、金额为负但摘要没写退款、交易日期无法解析。`state` ∈ `imported`（已入账）/ `matched`（账本已有）/ `held`（只登记不入账）；`missing` 只出现在预览响应里表示「待入账」，从不落库。
- **入账日期**：`occurred_on` = 银行的**交易日期**（不是记账日期），`post_on` 只作为登记字段保留，方便回溯银行自己的记账日。
- 账本匹配：同家庭、同卡、同一天、同金额且 `status='posted'` 的支出流水。命中 1 条 → `matched` 并记录该 `transaction_id`（不再记账）；命中 ≥2 条 → `held`，原因「无法唯一对应，请人工核对」。待补明细占位、以及被另一条明细行占用的流水都排除在匹配之外，因此两行明细不可能指向同一笔入账。
- 账期约束：带 `statement_id` 时按该账单的 `period_start_on..period_end_on` 过滤（起点为空按「至 `period_end_on`」处理），窗口外的消费行 `held` 并注明窗口；不带 `statement_id` 时只按卡与日期判定，也不写来源行。
- 逐行幂等：`row_key = SHA-256(交易日期或原文 \x1f 金额或原文 \x1f 卡尾 \x1f 币种 \x1f 摘要)`，同键重复出现的行用 `seq` 递增区分，`UNIQUE(household_id, account_id, row_key, seq)`。重复上传同一文件返回 `created:0`、`replayed:true`，只补真正新增的行；派生幂等键 `statement-detail:<row_key>`（`seq>0` 时追加 `#<seq>`）写入 `transactions.idempotency_key` / `journal_entries.idempotency_key`，**不读客户端的 `Idempotency-Key`**。若已入账流水被删除，对应的 `statement_details` 登记行在同一事务移除，重新上传同一行时会使用带 `~<n>` 后缀的新幂等键重新入账；更正流水则把登记行的 `transaction_id` 改指向新流水。
- 与占位互斥：本批存在可入账消费、且该账期还有未冲正的「待补明细」占位时，409 `placeholder_not_reversed` 并回显占位（`transaction_id`/`statement_id`/`amount_minor`/`period_start_on`/`period_end_on`/`due_on`），整批不写。是否冲正占位由用户决定，服务端不会自动冲掉整笔占位换取导入成功。
- 分类只由服务端决定：「账单补录」单层支出分类（`code=statement_detail`，`cat_<householdID>_statement_detail`）在写事务内按需 ensure（缺失则插入，被软删除则重新激活），不是默认种子；请求体里的 `category_id` 一律忽略，用户之后可用 `PATCH /transactions/{id}` 改分类。
- 一次性写入：每笔支出的 `transactions` 行与配平分录、全部 `statement_details` 登记行、`card_statement_sources` 来源行、审计日志在同一 `WithTx` 内完成，任一失败整体回滚，不会留下半张账单。审计动作 `import_statement_details`（`entity="account"`，`entity_id` 为卡账户 ID，payload 含 `rows`/`created`/`stored`/`amount_minor`/`statement_id`），仅在有新登记行或新来源时写。
- 来源追溯：`digest = SHA-256("card="+账户ID, "tail="+卡尾, 每行单元格)`，命中 `UNIQUE(household_id, digest)` 时不重复写来源行——同一份文件重传算一次，改用修正后的导出算新来源。
- 单次上限 3000 行（超出 400 `too_many_rows`），请求体上限 1 MiB（`decode` 统一限制）。

## 12. 健康检查（2 条）

| 方法 | 路径 | 鉴权 | 响应 | 失败 |
| --- | --- | --- | --- | --- |
| GET | `/api/v1/healthz` | 公开 | 200 `{app:"tinynest-api",status:"ok",phase:"v0.1"}`；`phase` 是历史标签，当前值仍为 `v0.1` | 非 GET → 405 `{status:"method_not_allowed"}` |
| GET | `/api/v1/readyz` | 公开 | 200 `{status:"ready",phase:"v0.1",check:"sqlite_quick_check_and_migrations"}`（SQLite）或 `check:"mysql_ping_and_migrations"`（MySQL） | 503 `{status:"not_ready",reason:"data_dir_unavailable"}` / `{reason:"database_unavailable"}`；非 GET → 405 |

`readyz` 的数据库检查为组合根注入：SQLite 执行 `PRAGMA quick_check`，MySQL 执行 ping；两者都校验迁移版本完整。

## 13. 幂等与家庭隔离规则

### 13.1 幂等

- 生效范围：`POST /transactions`、`POST /accounts/transfers`。其余写接口（PATCH/DELETE、分类/账户/预算、成员、邀请、管理员操作）**不**读取幂等键。
- 请求头：`Idempotency-Key: <调用方生成的唯一字符串>`；省略即不做去重。
- 存储：键写入 `transactions.idempotency_key`（唯一约束）与 `journal_entries.idempotency_key`（唯一约束）。
- 重放：同一家庭内已提交过该键时，直接返回 200 `{id,status:"posted",replayed:true}`，不重复记账；事务失败后还会再查一次，覆盖并发请求已提交同键的情况。
- 幂等键不跨家庭复用：回放查询按 `(idempotency_key, household_id)` 限定，其他家庭看不到该流水。
- 账单同步不使用 `Idempotency-Key`：去重靠数据库唯一约束 `(household_id, account_id, period_end_on)` 与来源 `UNIQUE(household_id, digest)`，以及邮箱配置 `version` 的乐观锁，因此重复点击同步不会产生第二行账单或第二条来源。
- 待补明细占位同样**不读客户端 `Idempotency-Key`**：去重靠 `statement_placeholders` 的 `PRIMARY KEY(household_id, statement_id)`，并额外写入服务器派生的键 `statement-placeholder:<statement_id>`（`transactions.idempotency_key` / `journal_entries.idempotency_key`），因此重复点击返回 409 `placeholder_exists`，不会产生第二笔占位支出。
- 账单明细补录也**不读客户端 `Idempotency-Key`**：幂等粒度是**行**而不是请求——`statement_details` 的 `UNIQUE(household_id, account_id, row_key, seq)` 决定哪些行已经见过，入账行再叠一层派生键 `statement-detail:<row_key>[#seq]`。同一份文件重复上传返回 200 `created:0, replayed:true`；文件里只有一行改了金额时，只有那一行会被入账。

### 13.2 家庭隔离与只读角色

- 所有财务 SQL 都以 `WHERE household_id=?` 限定；`journal_lines` 通过 `JOIN journal_entries ON entry_id` 继承家庭范围，不存在「先全库聚合再过滤」的查询。
- 跨家庭 ID 按不存在处理（404 或业务 400），不返回他人余额、流水或成员。
- `viewer` 角色：允许 GET 与登出、改自己资料、改自己密码；其他写操作 403「只读账号不能修改家庭账本」。
- CSRF 校验在会话内写请求上先于业务逻辑；缺失或错误返回 403 `forbidden`。公开端点与登出不经过该中间件（公开端点由各自的令牌/验证码/限流保护）。

## 房产与房贷

- `GET /properties` 列出当前家庭房产及上海业务日期。 `POST /properties` 创建房产、初始公积金快照及贷款配置。
- `GET /properties/{id}` 返回房产和逐期计划。 `PATCH /properties/{id}/funds` 按版本更新缴存及余额快照。
- `POST /properties/{id}/prepayment` 按版本、贷款、日期、本金和重算方式试算。策略 `custom_payment` 另需 `monthly_payment_minor`（新月供本息合计），按该月供重算至结清。实际提前还款使用 `commit=true` 并提供现有现金账户 `account_id` 与支出分类 `category_id`。计划、分录和支出流水在同一事务保存，响应返回 `transaction_id`。策略 `calibrate` 使用 `commit=true`、生效日、`remaining_principal_minor` 和 `monthly_payment_minor` 重新生成后续计划，金额 `amount_minor` 为零。校准只更新计划。金额均为整数分。
- 贷款按固定利率和整月计息，试算支持等额本息、等额本金、缩短期限和降低月供。公积金按配置顺序、余额日期和缴存日推演，银行实扣以账单为准。
- `GET /accounts?include=investments&investment_page=1&investment_order=desc` 返回默认每页五条 `page_items`、实际页码及全量汇总。可通过 `investment_page_size` 指定每页 1–50 条。排序方向支持 `asc` 和 `desc`。

## 理财建仓净值

- `GET /api/v1/investment-wealth-nav?institution=fund&code=000001` 需要登录及家庭身份。机构参数支持 `fund`（公募基金）、`cmb`（招商银行／招银理财）、`bocomm`（交通银行／交银理财）和 `other`（招商银行理财平台代销）。返回 `price_micros`、净值日期 `date` 和来源 `source`。无匹配净值返回 404，数据源故障返回 502。
- `GET /api/v1/investment-wealth-nav?view=catalog&q=产品名称或代码&risk=R2` 查询招行公开目录。支持 `R1` 与 `R2`，仅返回人民币、公募、开放中且数值型业绩比较基准完全落入 2.50%–4.00% 的产品。返回 `items` 与 `partial`，`partial=true` 表示仅筛查前 50 条。候选持有期和到账规则待核验。数据源故障返回 502。
- `GET /api/v1/investment-wealth-nav?view=pool` 返回后台自动筛选并评分排序的公共候选池。结果持久化保存于数据目录 `cmb-wealth-pool.json`，重启后立即恢复最后一次完整扫描结果；首次无缓存时启动即扫描，此后每日北京时间 08:00 与 20:00 自动定时扫描，失败后 15 分钟重试且保留上次完整结果。每个产品返回综合评分 `score`（满分 100）、推荐等级 `recommendation`（`强烈推荐`/`推荐`/`备选`/`谨慎`）、五维得分 `score_breakdown`（`return`/`basis`/`risk`/`liquidity`/`threshold`）与简评 `score_note`，列表默认按综合评分降序排列。
- 候选池可传 `risk`、`basis_min_bp`、`basis_max_bp`、`hold_max_days`、`year_min_bp`、`year_max_bp`。收益以基点传入，留空表示不限制，省略基准参数时默认 250–400 基点。返回 `running`、目录产品名明确标注的 `hold_days`、招行披露的近一年年化 `year_return_bp` 及多周期年化数组 `period_returns`（含近一月/近三月/近半年/近一年/今年以来/近三年/成立以来）。缺失指标无法匹配相应筛选条件。`POST /api/v1/investment-wealth-nav/scan` 触发本轮扫描并返回 202，并发时返回 409，两次手动扫描启动间隔至少 1 分钟。
- `GET /api/v1/investment-wealth-nav?view=performance&code=产品代码` 按需拉取招行最近 15 条日净值并计算近一周（7–14 个自然日内最接近 7 天）年化收益率 `week_return_bp`、`week_days`、`from_date`、`to_date` 与 `latest_nav_micros`。历史净值不足 7 天时 `week_return_bp` 为 `null`。数据源故障返回 502。
- `POST /api/v1/investment-operations` 的理财建仓可传 `trade_fee_rate_ppm`（百万分率，整数，0 表示免手续费）和 `valuation_price_micros`（初始估值净值）。自定义费率同时应用于建仓和后续交易。成交金额与份额仍由表单提交，净值用于市场估值。

## 投资流水和月度盈亏

`GET /accounts?include=investments&investment_history_page=1` 额外返回 `history`（默认每页 20 项，可通过 `investment_history_page_size` 指定每页 1–50 条）、`history_page`、`history_pages` 和 `monthly`。投资流水按家庭及 pfm 来源记录编号同步，独立存档，不重放到现有账户余额。银证划转的正负号从银行卡视角表示。

`POST /investment-transfers` 记录家庭内现金账户与证券或理财账户之间的资金划转。请求字段为 `id`（重试使用同一个 ID）、`cash_account_id`、`investment_account_id`、`direction`（`deposit` 转入投资或 `withdraw` 转回现金）、`occurred_on`、`amount_minor` 和可选的 `note`。请求成功后返回分录 `id`，两侧余额同时更新，且不计入收支。投资流水与现金账户流水均可查询划转记录。`cash_minor` 包含本地转账净额。证券账户有本地划转后，pfm 快照刷新保留现有现金基数。`monthly` 用相邻月份最新证券账户权益的变化扣除净入金，显示估值日期及账户覆盖数。

`investments.dividend_reminders` 返回 pfm 已通过登记日资格检查的未确认事件。确认复用投资操作接口，传事件 ID 作为操作 ID 和 `dividend_reminder=true`，实际金额与发生日期由用户核实。提醒处理与分红操作在同一事务完成。

迁移 020 加入投资投影。独立的 `tinynest-pfm-investments.timer` 定期运行 `pfm-sync investments`，使用已有同步账户。该账户另需读取 pfm 的 `account_invest`、`account_stockaccount`、`account_accountsnapshot` 、`stock_dividend_alert`、`account_accountlabel` 和 `account_label`，读取 TinyNest 的投资账户/持仓，并读写迁移 020 的三张投影表。

## 持仓股息率及 pfm 房产导入

家庭写入成员可以通过 `PUT /investment-accounts/{id}/settings` 保存投资账户名称 `name` 和股息目标 `dividend_targets_minor`。名称保存为本地显示名，PFM 同步继续使用原账户标识。目标为证券账户独立配置的年度正整数分金额，最多 12 个，自动升序，空数组清除计划。理财账户可以改名，且须提交空数组。

`GET /accounts?include=investments` 在配置了计划的证券账户上返回 `dividend_targets_minor` 和 `trailing_dividends_minor`。进度按上海业务日期统计近 12 个月已记录的实收净股息，包括本地分红及差别税、已匹配的 PFM 分红及其更正。去年同日为起点且不含，当日为终点且包含。无日期的快照总额不计入进度。

持仓的 `dividend_yield_bp` 使用累计记录股息除以持仓成本，`manual_dividend_yield_bp` 独立展示。家庭写入成员可调用 `PUT /investment-holdings/{id}/dividend-yield` 保存基点值或以 `null` 清除。手填值只作查看，不改变股息金额或盈亏。

迁移 021 扩充 MySQL 房产 JSON 容量。维护脚本 `scripts/pfm-import-properties.mysql.sql` 按已绑定的 pfm 家庭成员导入启用的房产、冲还账户及未来计划；默认回滚，指定 `@pfm_apply=1` 才提交。来源 ID 固定，重跑不覆盖已经导入的房产。未来贷款计划保留 pfm 的逐期金额，TinyNest 新记提前还款后按当前利率和重算策略更新受影响期数。

## 持仓分红历史与房产摘要

投资持仓返回累计已观察股息、投入、总股息率、按自然年统计的股息率和最近 12 笔操作。投入使用期初已知成本及累计买入支出（含手续费），卖出和修改保本价不改变累计投入。年度分子只含有日期的净股息，按当年末（当前年截至查询日）的累计投入计算；手填股息率独立展示。pfm 已匹配的分红流水定期按来源标的关联。早期仅有快照或调整过保本价的持仓，使用可恢复的期初成本。

`GET /properties` 返回轻量摘要，包括预计剩余本金、公积金账面余额和下次还款。摘要的 `loans` 按配置顺序返回每笔贷款的名称、预计剩余本金、下次还款日和下次月供（本息合计）。已结清的贷款余额为零且无下次还款日。房产明细按 ID 加载，返回用于展示的还款计划，省去重复的原始导入计划。

## 持有浮窗：操作历史、删除与投资搜索

- `GET /investment-holdings/{id}/operations` 返回 `{holding, items, has_more}`。传入从 1 开始的 `page` 启用后端分页，`page_size` 默认 5、允许 1–50。省略 `page` 时仍返回完整历史。按业务日期倒序，同日本地操作排在 pfm 分红前，本地操作和 pfm 分红各自按记录序号倒序。pfm 分红只读，具备账本写权限的成员可删除最新写入的本地操作。家庭成员可修改 PFM 导入记录的历史展示。
- `PUT /investment-holdings/{id}/trade-fee` 保存单个持仓的交易费率。整数 `rate_ppm` 为百分数乘以 10,000，范围 0–1,000,000，`null` 恢复默认，0 免手续费。自定义费率按成交总额四舍五入到分，无最低收费，覆盖建仓、加仓、减仓和清仓；历史交易更正使用原交易的费率。持仓详情及本地交易记录返回 `trade_fee_rate_ppm`。
- `POST /investment-operations` 的 `sell` 支持减仓或赎回全部份额。全部赎回后持仓状态为 `closed`，成交金额和手续费沿用减仓规则；超过可售份额时拒绝入账。
- `POST /investment-operations` 的 `reconcile` 操作按对账结果校准现有理财的份额、净值和总持仓成本，分别使用 `quantity_micros`、`valuation_price_micros` 和 `amount_minor`。校准存为独立估值操作并写审计，原交易与分录保持不变。
- `POST /investment-operations` 可传 `replaces_id` 修改同一持仓的本地操作，保留操作类型且使用新的请求 ID。旧分录冲正、新记录入账和后续持仓快照重算在同一事务完成，后续交易的已入账分录保留。若更正会使后续交易无效，整笔回滚。历史查询通过 `editable` 标识可修改记录。
- `PATCH /investment-holdings/{id}/imported-operations/{operation}` 接受 `occurred_on`、有符号整数 `amount_minor` 和 `note`，可选填正整数 `trade_price_micros`（每单位成交价乘 1,000,000）和 `trade_quantity_micros`（成交数量乘 1,000,000）。旧记录的成交价和数量留空，省略参数保留原值。同一家庭所有成员均可更正属于该标的的 PFM 历史行，含只读成员。更正随 PFM 源 ID 保留，适用于标的历史展示，原始投影、分录和统计口径不变。
- `DELETE /investment-holdings/{id}/imported-operations/{operation}` 允许同一家庭成员删除本项目投资历史中的 PFM 记录。删除标记在分页前生效，PFM 刷新后仍保留；PFM 原始记录、持仓快照和账本分录不作变更。
- `DELETE /investment-operations/{id}` 在同一事务内删除一条本地操作：按操作类型还原持仓份额、净成本、累计股息与券商现金，冲正主分录与手续费分录（迁移 `025` 记录 `fee_entry_id` / `fee_transaction_id`，更早的操作按遗留规则找回），并复位对应分红提醒。非最新操作、已冲正、手续费结构缺失或遗留结构不满足时统一返回 409 `investment_conflict`，消息分别对应 `investment_operation_not_latest` / `investment_operation_reversed` / `investment_operation_fee` / `investment_operation_legacy`；跨家庭 ID 返回 404。
- `GET /accounts?include=investments` 支持 `investment_q`：按持仓名称、代码或投资账户名做大小写不敏感过滤，`investment_page` / `investment_history_page` / `investment_order` 照常生效；搜索词去空格后超过 50 个字符返回 400 `invalid_request`「投资搜索词过长」。
- 证券/理财名称搜索建议复用 `GET /stock-market` 同源代理，新增允许上游 `https://searchapi.eastmoney.com/api/suggest/get`：只接受恰好 `input`、`type=14`、`token`、`count` 四个参数，`input` 限 1–20 个汉字/字母/数字或 `.*_-`，`count` 限 1–10；其余来源与多余参数一律 400 `invalid_market_source`。

### 家庭资产配置

- `GET /api/v1/asset-allocation` 返回当前家庭的 `{ settings, revision }`。未保存时为 `{ "settings": null, "revision": 0 }`。
- `PUT /api/v1/asset-allocation` 接收相同结构，保存分类、目标比例、偏离阈值及手填资产。请求携带读取到的版本，保存成功后版本递增。版本已变化时返回 `409 allocation_conflict`。只读成员只能读取。
- 原先有浏览器本地配置的成员首次打开资产页时，若家庭尚未保存配置，页面会自动上传旧配置。之后各设备在打开或刷新资产页时读取家庭配置。

## 工作与时薪计算器

统一前缀 `/api/v1/work`，要求会话，写操作校验 CSRF。家庭和用户从会话取得，管理员不能代查。所有金额为整数分，日期按上海时区。期间以路径为准。首次写 revision 为 0，更新和恢复排班带上最近读取的 revision。冲突返回 409 `work_conflict`，非法日期、未来实录、班次或金额返回 400。

| 方法与路径 | 约定 |
| --- | --- |
| GET /settings | 返回 today 和按生效月倒序的 items。 |
| PUT /settings/{month} | 保存 YYYY-MM 的配置并返回新版列表。生效至下一版本之前，保留手动记录。 |
| GET /calendar?month=YYYY-MM | 返回 month、today、有效 rule、days 及统计。尚未配置时仅返回 month 与 today。 |
| PUT /days/{date} | 以 YYYY-MM-DD 为上班日，保存一条覆盖，返回该月日历。 |
| DELETE /days/{date}?revision=N | 恢复默认排班并返回该月日历，不删除账本流水。 |

配置示例

```json
{"revision":0,"salary_minor":1500000,"before_tax":false,"mode":"five","mask":31,"anchor":"2026-12-14","long":true,"shift":{"start":540,"end":1080,"next":false,"breaks":[[720,780],[1080,1110]]}}
```

mode 的 five、six、alternate、custom 依次表示双休、单休、大小周、自定义。mask 的最低位是周一。大小周的 anchor 是参考周周一，long 为真时该周上六天。班次使用午夜起的分钟数，next 表示次日下班，最长 24 小时。休息段按每日重复，结束早于开始视为跨夜，取与班次相交部分的并集。税前税后仅作标注。

每日实录示例

```json
{"revision":0,"kind":"extra","pay_minor":80000,"shift":{"start":540,"end":1080,"next":false,"breaks":[[720,780]]}}
```

先用常规排班，再叠加放假与补班，最后应用手动覆盖。work 计入计划和工时，extra 仅计入工时及额外收入，rest 移除计划且工时、额外收入归零。一个日期只计一次。days 逐日包含 date、label、planned、minutes、record。fetched 为缓存更新时间，0 表示无有效缓存。

- static_minor 按月薪乘 12，除以 52 周及每周平均净工时。大小周按 5.5 天。
- actual_minor 将月薪按已过计划日 passed 占全月计划日 planned 的比例折算，加上累计额外收入 extra_minor，再除以累计实际工时。minutes 是累计分钟，含今天。缺少记录的计划日按标准班次估算，estimated 表示估算天数。
- forecast_minor 用月薪加累计额外收入除以累计与剩余工时之和。left 是剩余计划分钟。除数为零时省略相应结果。按整数比运算，显示时薪时四舍五入到分。

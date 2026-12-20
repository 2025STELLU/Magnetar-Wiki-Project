# 旧 /-/admin 与新 /-/console 功能对齐审计

- 仓库：`repo/`，HEAD `a11af20`（工作区干净，本次只读，未改仓库）
- 审计日期：2026-12-20
- 旧后台：`internal/admin/*.go` + `internal/admin/templates/*.html`，挂载于 `cmd/magnetar/main.go:461-462`（`admin.Bare` / `admin.Prefix`），构造于 `cmd/magnetar/articles.go:222`
- 新后台：`frontend/reactive/pages/console/*.tsx`（路由 `/-/console/*`，菜单定义 `Console.tsx:25-58`），API 封装 `frontend/api/console*.ts`，后端 `internal/webapi/console*.go`（前缀 `/pw-api/console/...`）
- 判定：**full** = 可直接删旧页；**partial** = 缺项见“缺口”；**none** = 控制台没有

## 0. 总览

| # | 旧路由 | 旧 handler | 进入权限 | 控制台对应 | 判定 |
|---|---|---|---|---|---|
| 1 | `/-/admin/`（仪表盘 + 更新通知） | `dashboard.go`, `update.go` | 任一 staff | `ConsoleDashboard.tsx` / `GET /pw-api/console/overview` | partial |
| 2 | `/-/admin/update/{check,postpone,skip,now}` | `update.go` | 超管 POST | `ConsoleThemes.tsx` / `POST /pw-api/console/themes/check_update`（只读缓存） | none（实质） |
| 3 | `/-/admin/site/` | `site.go`, `upload.go` | `manage_site` | `ConsoleSite.tsx` / `GET,POST /pw-api/console/site/settings` | partial |
| 4 | `/-/admin/themes/[new|{id}]` | `theme.go` | `manage_site` | `ConsoleThemes.tsx`, `ThemeGallery.tsx` / `themes/list`, `themes/activate` | partial（增删改 CSS 无） |
| 5 | `/-/admin/pages/[{id}]` | `pages.go` | `edit_articles` | `ConsolePages.tsx` / `pages/list|detail|delete|permissions` | partial |
| 6 | `/-/admin/page-categories/` | `category.go` | `manage_categories` | `ConsolePageCats.tsx` / `page-categories/*` | full |
| 7 | `/-/admin/tags/` | `tag.go` | `manage_tags` | `ConsoleTags.tsx` / `tags/list|save|delete` | full（小差异） |
| 8 | `/-/admin/tag-categories/` | `tag.go` | `manage_tags` | `ConsoleTags.tsx` / `tags/save_category|delete_category` | full |
| 9 | `/-/admin/users/`（列表） | `user.go` | `manage_users` | `ConsoleUsers.tsx` / `GET /pw-api/console/users/search` | partial（弱） |
| 10 | `/-/admin/users/{id}`（编辑） | `user.go`, `sanction.go` | `manage_users` + 等级比较 | `ConsoleMember.tsx` / `users/detail`, `users/update` | partial |
| 11 | `/-/admin/users/new` | `useractions.go` | `invite_members` | — | none |
| 12 | `/-/admin/users/bot` | `useractions.go` | `manage_bots` | — | none |
| 13 | `/-/admin/users/invite`（邮件邀请） | `useractions.go` | `invite_members` | — | none |
| 14 | `/-/admin/users/invite-link` | `useractions.go` | `invite_members` | `ConsoleInvites.tsx` / `POST invites/create` | partial |
| 15 | `/-/admin/users/claim-link` | `useractions.go` | `invite_members` | — | none |
| 16 | `/-/admin/users/{id}/activate` | `useractions.go` | `manage_users`（farm 模式超管） | — | none |
| 17 | `/-/admin/users/{id}/reset-votes` | `useractions.go` | `reset_member_votes` | — | none |
| 18 | `/-/admin/users/{id}/activity` | `useractivity.go` | `manage_users` | — | none |
| 19 | `/-/admin/roles/[new|{id}]` | `role.go`, `grants.go` | `manage_roles` | `ConsoleRoles.tsx` / `roles/list|permissions|save|delete` | partial |
| 20 | `/-/admin/role-categories/` | `role.go` | `manage_roles` | `ConsoleRoles.tsx` / `roles/save_category|delete_category` | full |
| 21 | `/-/admin/invite-links/` | `ticket.go` (`invites`) | `manage_users` | `ConsoleInvites.tsx` / `invites/list|revoke` | full（列表上限 100） |
| 22 | `/-/admin/forum-sections/` | `forum.go` | `manage_forum` | `ConsoleForum.tsx` / `forum/list|save_section|delete_section` | partial |
| 23 | `/-/admin/forum-categories/` | `forum.go` | `manage_forum` | `ConsoleForum.tsx` / `forum/save_category|delete_category` | partial |
| 24 | `/-/admin/forum-posts/` | `forumposts.go` | `manage_forum` | `ConsoleForumPosts.tsx` / `forum-posts/*` | full（小差异，控制台更强） |
| 25 | `/-/admin/reports/[{id}]` | `report.go`, `ticket_notify.go` | `view_user_reports` | `ConsoleReports.tsx` / `reports/list|detail|handle` | partial（含 1 个回归 bug） |
| 26 | `/-/admin/tickets/[{id}]` | `ticket.go`, `ticket_notify.go` | `view_user_tickets` | `ConsoleTickets.tsx` / `tickets/*?type=ticket` | partial |
| 27 | `/-/admin/membership-applications/[{id}]` | `ticket.go` | `review_membership_applications` | `ConsoleTickets.tsx` / `tickets/*?type=application` | partial |
| 28 | `/-/admin/admin-log/` | `adminlog.go` | `view_actions_log` | `ConsoleAdminLog.tsx` / `admin-log/list` | partial |
| 29 | `/-/admin/suspicious/` | `suspicious.go` | 仅超管 | `ConsoleInvites.tsx` / `GET,POST invites/suspicious` | full |
| 30 | `/-/admin/login`, `/-/admin/logout`, 未登录/无权限页 | `admin.go` | — | 控制台自带登录跳转 | 需重定向 |

控制台独有（旧后台没有，无需对齐）：等级阈值 `ConsoleLevels`、子站 `ConsoleSubsites`/`SubsiteRoles`/`SandboxQuotas`、页面 ACL `ConsolePagePermissions`/`PageAccessPreview`、用户名样式 `users/style`、工作台 `ConsoleWorkbench`、论坛帖删除/锁帖、可疑地址按用户列 IP。

---

## 1. 仪表盘 `/-/admin/` — `dashboard.go` + `templates/dashboard.html`

| 旧功能 | 细节 | 控制台 | 状态 |
|---|---|---|---|
| 待办队列计数 | 待处理举报（`view_user_reports`）、待处理工单（`view_user_tickets`）、待处理入站申请（`review_membership_applications`）、未使用邀请数 `OpenInviteCount`（`manage_users`），各自链到筛好的列表 | `overview` 返回 `pending_reports`、`pending_tickets`（工单+申请合并）、`users`、`articles` | partial：申请与工单不分开；无未用邀请数；卡片链接不带筛选 |
| 最近 8 条站点改动 | `SiteChanges` + `changelog.Of`（flags、评论、作者链接），链接 `/system:recent-changes` | 无 | none |
| 最近 8 条管理操作 | `AdminNotes(…, 8)`（`view_actions_log`） | 无（需进日志页） | none |
| 站点信息摘要 | 标题、设置、“去站点设置”（`manage_site`） | 无 | none（低价值） |
| 版本号 + “立即检查更新”按钮 + 检查结果提示 | 超管；POST `/-/admin/update/check` → `Updates.CheckNow` | 版本号/最新版本在 `ConsoleThemes` 显示，按钮只读缓存 | 见 §2 |
| 邮件状态 | — | `overview.mail_status`（控制台独有） | — |

## 2. 系统更新 `/-/admin/update/*` — `update.go`（以及 `layout.html` 中每页顶部的更新通知）

| 旧功能 | 细节 | 控制台 | 状态 |
|---|---|---|---|
| 每个后台页顶部的更新通知条 | 超管可见：以 root 运行警告、端口暴露警告（`Updates.Exposed`）、检查失败（含日志路径）、已排期更新（时间/发布说明）、可用更新（原因）、已更新、已回滚（含错误） | 仅 `ConsoleThemes` 显示 current/latest/has_update | none |
| 推迟 `postpone` | `Updates.Postpone` + 记管理日志 | 无 | none |
| 跳过此版本 `skip` | `Updates.Skip` | 无 | none |
| 立即开始 `now` | `Updates.StartNow`（`Startable` 判定） | 无 | none |
| 立即检查 `check` | `Updates.CheckNow`（联网） | `themes/check_update` 刻意只读 DB 缓存，不联网（`console_themes.go:198-203`） | none |
| — | 控制台“去更新”按钮链到 `GET /-/admin/update`，但旧 handler 对非 POST 直接 `next.ServeHTTP` → **该链接现在就是 404** | `ConsoleThemes.tsx:173` | 现存 bug |

复用：`update.Board`（`Deps.Updates`）的 `Notices/Problem/Postpone/Skip/StartNow/CheckNow/Startable/State`；`admin/update.go` 的 `updateNotices` 逻辑可直接搬到一个 `console_update.go`；`update_test.go` 用例可迁移。

## 3. 站点设置 `/-/admin/site/` — `site.go`, `upload.go`, `setting_choice.go`

| 字段/操作 | 旧 | 控制台 `console_site.go` | 状态 |
|---|---|---|---|
| title, headline, home_page, footer_license, signup_notice, password_help, email_policy, language, time_zone | ✔ | ✔ | full |
| slug/domain/media_domain（farm 模式非超管只读） | ✔ `changedIdentity` | ✔ `can_change_addresses` | full |
| 当前主题 / 系统页主题 | ✔ | ✔ `theme_id`, `system_theme_id` | full |
| rating_mode, can_user_create_tags | ✔ | ✔ | full |
| default_role / verified_role（需 `manage_permissions`） | ✔ | ✔（且校验可分配性） | full |
| **站点图标 `icon` 上传/清除** | multipart，png/jpg/gif/webp/ico ≤2MB，写入 `Files/…/sites/` | 无 | **none** |
| **登录页图标 `auth_icon` 上传/清除** | 同上；`forbidden` 页与登录页使用 | 无 | **none** |
| **密码入组**：membership_password_enabled / membership_password / membership_password_role | 需 `manage_permissions`（farm 模式需超管）；被 `internal/modules/membershipbypassword.go` 使用 | 控制台刻意不返回不写入（`console_site_test.go:80,165` 断言原值保留） | **none** |
| 错误提示：地址冲突、非法选项 | ✔ | ✔ | full |

复用：`admin/upload.go`（`store/freeName/cleanName/pickIcon`、`siteIcons`、`roleIcon` 规则）应抽成公共包（如 `internal/upload`）供 webapi 用；`db.SaveSite(..., mayAutoRoles)` 已支持密码入组三字段。

## 4. 主题 `/-/admin/themes/` — `theme.go`

| 操作 | 旧 | 控制台 | 状态 |
|---|---|---|---|
| 列表 | `DB.Themes` | `themes/list` | full |
| 启用主题 | 经站点设置 | `themes/activate`（含预设） | full（更强） |
| **新建主题**（name/slug/mode=inline|external/css/external_url），可从预设复制 `?preset=` (`Assets.PresetCopy`) | ✔ | 链回旧后台 `/-/admin/themes/new`（`ConsoleThemes.tsx:126`, `ThemeGallery.tsx:156`） | **none** |
| **编辑主题 CSS**，保存时写 `Files/theme/{site}/{slug}.css`（`writeThemeCSS`），slug 冲突提示 | ✔ | 链回旧后台 `/-/admin/themes/{id}`（`ConsoleThemes.tsx:139`） | **none** |
| **删除主题** | ✔ | 无 | **none** |

复用：`DB.Theme/SaveTheme/DeleteTheme`、`ErrThemeSlugTaken`、`writeThemeCSS`（需搬出 admin 包）、`checkTheme`。

## 5. 页面 `/-/admin/pages/` — `pages.go`

| 操作 | 旧 | 控制台 `console_pages.go` | 状态 |
|---|---|---|---|
| 列表 + 关键词 `q` + 分页 | `AdminPages` 每页 50 | `pages/list`（`ConsoleVisiblePages`，按可见性过滤，20/页） | full |
| **按分类筛选 `c`** | ✔ | 无 | partial |
| 详情 | 源码编辑页 | `pages/detail`（摘要、修订数、锁定、can_delete） | — |
| **编辑源码+标题**（经 article API PUT） | ✔ | 无（可走前台编辑器） | none（可接受前台替代） |
| **重命名** `action=rename` | ✔ | 无（前台页面工具可） | none（可接受前台替代） |
| 删除 | 批量，带确认页 | 单个 `pages/delete`（需 `delete_articles`） | partial（无批量） |
| **批量回退 N 个版本** `action=revert&steps=` | ✔ 带确认 | 无 | **none** |
| **批量 index / noindex**（`SetArticleIndexed`，仅此处调用） | ✔ | 无；全仓库无其它入口 | **none** |
| 页面 ACL 编辑 + 访问预览 | 无 | `pages/permissions[/preview]` | 控制台独有 |

权限：旧入口需 `edit_articles`，单页再走 `pageEditAllowed`（受保护/ACL）；控制台 `checkedPage` 等价。复用：`callArticle`（进程内调 article API）、`revertTarget`、`DB.SetArticleIndexed`。

## 6. 页面分类 `/-/admin/page-categories/` — `category.go`

字段：name、is_indexed、rating_mode、can_user_create_tags、theme、nav_top、nav_side、删除（`DeleteCategoryNamed`）、按角色 allow/deny 覆盖（仅 articles/forum 组，需 `manage_permissions`）。
控制台 `console_pagecats.go`（list/get/save/delete）全部覆盖，另加 description。**full**。

## 7–8. 标签 / 标签分类 `/-/admin/tags/`, `/-/admin/tag-categories/` — `tag.go`

- 标签：name、category、is_indexed、删除；列表 `q` + 分页。控制台 `tags/save|delete` 全覆盖；列表一次拉 5000 条（`console_tags.go` `AdminTags(...,"",5000,0)`），无服务端搜索/分页。**full**（超大站点需注意）。
- 分类：name、slug、description、priority、删除。控制台全覆盖。**full**。

## 9. 用户列表 `/-/admin/users/` — `user.go` `userList`

| 功能 | 旧 | 控制台 | 状态 |
|---|---|---|---|
| 浏览全部用户（无需关键词）+ 分页 50 | `AdminUsers` | 只有 `users/search`：至少 2 字、最多 20 条，按用户名子串（`SearchUsers`） | **partial** |
| 筛选：类型 normal/wikidot/bot/system | ✔ | 无 | none |
| 筛选：角色（角色列表页“查看成员”链接 `?role=`） | ✔ | 无 | none |
| 筛选：已封禁 `state=banned` | ✔ | 无 | none |
| 显示邮箱列（`view_sensitive_info`，farm 模式需超管） | ✔ `canSeeAccountEmail` | 无 | none |
| 状态列、wikidot 用户显示 wikidot 名 | ✔ | 结果只有 id/username/display_name/level | partial |
| 顶部入口：新建用户 / 邮件邀请 / 邀请链接 / 认领链接 / 新建机器人 | ✔ | 仅“邀请链接”在 `ConsoleInvites` | 见 §11-15 |

复用：`DB.AdminUsers(ctx, site, q, kind, roleID, banned, limit, offset)` 可直接包一个 `GET /pw-api/console/users/list`。

## 10. 用户编辑 `/-/admin/users/{id}` — `user.go` `userForm/saveUser`, `sanction.go`

可编辑门槛：超管，或目标 `OperationIndex` 大于操作者（`mayEdit`）。控制台用 `db.ConsoleCanEditMember`，等价。

| 字段/操作 | 旧权限 | 控制台 `users/detail` + `users/update` | 状态 |
|---|---|---|---|
| 角色勾选（非内置） | 超管或 `manage_permissions`，不能动超管目标 | `action=role`，逐个授予/移除，且按等级过滤可分配角色 | full |
| 制裁 ban/mute/edit/rating（到期时间、原因、设置时间） | 各自 `ban_members` / `mute_members` / `restrict_member_editing` / `restrict_member_rating` | `action=ban|mute|edit|rating` | full |
| display_name、bio | 超管 | `action=profile`（超管） | full |
| is_active+inactive_until / is_forum_active+forum_inactive_until / can_send_direct_messages+until | 超管 | `action=login|forum|messages` | full |
| **username 改名** | 超管 | 无 | **none** |
| **wikidot_username** | 超管 | 无 | **none** |
| **is_superuser 开关** | 超管 | 无 | **none**（关键：控制台无法授予/撤销超管） |
| **email 查看/修改** | 超管 + `view_sensitive_info` | 无 | **none** |
| **最后登录时间 + IP**（`LastSeen`） | 超管 | 无 | **none** |
| 编辑时区 `editor_zone` | — | 前端用本地时间转 ISO | full |
| 管理日志 | `noteID(AdminChanged)` | `ChangeConsoleMember` 内部记录（未逐项核实） | — |
| “旧版页面”链接 | — | `ConsoleMember.tsx:119` 链到 `/-/admin/users/{id}` | 删除前须移除 |

## 11–17. 用户相关动作 — `useractions.go`

| 旧路由 | 表单字段 / 行为 | 权限 | 控制台 | 状态 |
|---|---|---|---|---|
| `users/new` 新建用户 | username、display_name、password（留空自动生成 20 位并**只显示一次**，≥8 位）、is_active、must_change_password、join_site（授 `member` 角色）、roles（需 `manage_permissions`）；重名校验 | `invite_members` | 无 | **none** |
| `users/bot` 新建机器人 | username（随机 32B 凭据，`CreateBot`） | `manage_bots` | 无 | **none** |
| `users/invite` 邮件邀请 | email、roles；建 invited user + 邀请链接（delivery=email）+ 发信；无 mailer 时报错 | `invite_members` | 无 | **none** |
| `users/invite-link` 邀请链接 | email、**roles**；返回链接 | `invite_members` | `invites/create`（仅 email，**不能预授角色**，且只检查 `manage_users`） | partial + 权限变宽 |
| `users/claim-link` Wikidot 账号认领链接 | 从 `UnclaimedWikidotUsers` 选（名/大小写/#id 匹配 `pickUnclaimed`）、roles；kind=claim | `invite_members` | 无 | **none** |
| `users/{id}/activate` 给已有（wikidot）用户发激活邮件 | email、roles；改邮箱并发 claim/register 链接 | farm 模式需超管 | 无 | **none** |
| `users/{id}/reset-votes` 清空该用户全部评分 | 确认页 → `ResetUserVotes` | `reset_member_votes` | 无 | **none** |

复用：`mintLinkAs`、`generatedPassword`、`grantPicked/grantableRoles`、`joinSite`、`pickUnclaimed`、`sendInvite`（`Deps.Mail` + i18n `email.invite-*`）、`DB.CreateUser/CreateBot/CreateInvitedUser/CreateInviteLink/SetMustChangePassword/SetEmail/ResetUserVotes/UnclaimedWikidotUsers`。`console_invites.go:create` 已复制了一份 mint 逻辑，应与 `mintLinkAs` 合并。webapi `Deps`（`internal/webapi/webapi.go`）目前有 `Files`、`PlatformMailStatus`，但**没有 mail sender、`update.Board`、`static.Assets`**，邮件邀请/激活、更新操作、主题预设复制都需要先给 webapi `Deps` 注入这些依赖。

## 18. 用户活动 `/-/admin/users/{id}/activity` — `useractivity.go`

三个标签 `show=`：编辑记录（`SiteChanges` 按用户）、评分记录（`RatedBy`；有 `view_votes_timestamp` 才显示时间）、论坛帖（`UserPosts`），各自分页。控制台：**none**（公开个人页 `userpage.go:435` 只覆盖论坛帖）。

## 19–20. 角色 / 角色分类 — `role.go`, `grants.go`

| 字段/操作 | 旧 | 控制台 `console_roles.go` | 状态 |
|---|---|---|---|
| 列表；标记“管理类”角色（含 tickets/members/admin 组权限）；“查看成员”链接 | ✔ | 列表有；无“管理类”标记；无成员链接（因控制台无按角色列用户） | partial |
| slug（内置/等级角色锁定）、name、category、is_staff（含确认） | ✔ | ✔（`may_set_staff` 更严） | full |
| short_name | ✔ | 以 `description` 字段写入 `ShortName` | full |
| 权限矩阵 allow/deny（需 `manage_permissions`） | ✔ | ✔ | full |
| 删除（内置不可） | ✔ | ✔ | full |
| 等级越权保护 `outranked` | ✔ | ✔ | full |
| **排序 index（数值，决定 OperationIndex 等级高低）** | 可编辑 | 新建自动排在末位（`qNewConsoleRoleRank`），**无法调整** | **none** |
| **group_votes、votes_title**（评分分组显示） | ✔ | 无（保存时保留旧值） | **none** |
| **inline_visual_mode、profile_visual_mode** | ✔ | 无（新角色默认 hidden） | **none** |
| **徽章 badge_text / badge_bg / badge_text_color / badge_show_border** | ✔ | 无 | **none** |
| **图标颜色 color、SVG 图标上传 icon** | ✔ `roleIcon` | 无 | **none** |
| 角色分类：增/改名/删 | ✔ | ✔ | full |

结论：角色的“外观/展示”整块缺失；控制台新建的角色无法设置徽章/图标/显示模式，只能回旧后台。

## 21. 邀请链接列表 `/-/admin/invite-links/` — `ticket.go invites`

列表（类型、对象、创建、激活）+ 分页 + 删除。控制台 `invites/list`（固定前 100 条、无分页）+ `invites/revoke`，并显示完整 URL。**full**（>100 条时不全）。

## 22–23. 论坛分区 / 分类 — `forum.go`

| 字段 | 旧 | 控制台 `console_forum.go` | 状态 |
|---|---|---|---|
| 分区 name、description、删除 | ✔ | ✔ | full |
| **分区 order、is_hidden、is_hidden_for_users** | ✔ | 不可改（保存时保留旧值，新建为 0/false，`console_forum.go:148-149` 注释） | **none** |
| 分类 section、name、description、删除 | ✔ | ✔ | full |
| **分类 order、is_for_comments** | ✔ | 不可改 | **none** |

## 24. 论坛最新帖 `/-/admin/forum-posts/` — `forumposts.go`

旧：只读列表（作者、分类、帖、链接到 `/forum/t-{thread}#post-{id}`），`comments=off` 可排除页面评论区，分页。
控制台：搜索 + 分类筛选 + 详情 + 删除 + 锁帖。缺：排除评论区开关（`AdminForumPosts` 无此条件）、直达帖子链接（未核实前端是否有）。**full**（小差异）。

## 25. 举报 `/-/admin/reports/` — `report.go`

| 功能 | 旧 | 控制台 `console_reports.go` | 状态 |
|---|---|---|---|
| 列表按状态 pending/reviewed/dismissed/全部 + 分页 | ✔ | ✔ | full |
| 详情：举报人、被举报人、原因、附带消息、时间 | ✔ | ✔ | full |
| **超管查看双方完整私信记录** (`MessagesBetween`) | ✔ | 控制台详情无；但已有 `GET /pw-api/admin/reports/{id}/full-conversation`（`webapi/admin.go:42`，超管）可直接复用 | **none（后端已有）** |
| 设置状态（含改回 pending） | 任意状态 | 仅 `dismiss` / `action_taken` | partial |
| 管理员备注 admin_notes | ✔ | ✔ `note` | full |
| **给举报人回复 reply** | ✔ | 无；且 `handle` 调 `ReviewReport(..., note, "", ...)` **会把已有回复清空**（`console_reports.go:228`）——回归 bug | **none + bug** |
| **结果通知举报人**（`tellSubmitter` → `NotifyTicketResult`） | ✔ | 无（工单有，举报没有） | **none** |

## 26–27. 工单 / 入站申请 — `ticket.go`, `ticket_notify.go`

| 功能 | 旧 | 控制台 `console_tickets.go` | 状态 |
|---|---|---|---|
| 列表按状态 + 分页；两种 kind 分别受 `view_user_tickets` / `review_membership_applications` 控制 | ✔ | ✔（`ticketPerm(kind)`） | full |
| 详情（主题、正文、来源页、审核人、时间） | ✔ | ✔ + 消息串 | full |
| 回复 + 通知提交者 | ✔ | `tickets/reply` + `tellSubmitter` | full |
| 状态 approved/rejected/closed + 备注 | ✔ | `tickets/handle` | full |
| **改回 pending（重开）** | ✔ | 不支持 | partial |
| 申请通过时授予角色（需 `manage_permissions`） | 下拉选角色 | 前端只有**手填角色 ID 的文本框**（`ConsoleTickets.tsx:299-302`），无角色列表 | partial（可用性差） |

## 28. 管理日志 `/-/admin/admin-log/` — `adminlog.go`

| 功能 | 旧 | 控制台 `console_adminlog.go` | 状态 |
|---|---|---|---|
| 列表 + 分页 | ✔ | ✔（offset/total） | full |
| **按 screen（模块）筛选**，下拉来自 `AdminNoteScreens` | ✔ | 无；响应里也**不返回 screen 字段** | partial |
| 按操作人 / 动作筛选 | 无 | ✔ | 控制台更强 |
| 模块名本地化（`screenLabel` 依赖旧 `screens` 注册表） | ✔ | — | 删旧包后需在 webapi 提供 slug→i18n 映射 |

注意：控制台写日志用的 screen 名（`invite-links`、`reports`、`roles`、`forum-sections`…）沿用旧 slug，删除旧包后历史日志仍可读，但 `screenLabel` 消失。

## 29. 可疑地址 `/-/admin/suspicious/` — `suspicious.go`

旧：显示地址总数，确认后清空全部或指定用户 ID 的 IP（仅超管）。控制台 `invites/suspicious` GET（逐用户列 IP）/POST（可选 `user_id`），超管校验一致。**full**。（旧 `/pw-api/admin/sus` 也存在，前端 `frontend/api/user.ts:43` 在用。）

## 30. 外壳与访问控制 — `admin.go`, `nav.go`, `layout.html`

- `/-/admin` → 301 `/-/admin/`；`/-/admin/login*` → 站点登录；`/-/admin/logout*` → 登出；未登录 → 登录页带 `to=`；非 staff → 403 提示页（使用站点 `auth_icon`）。
- staff 判定 `pageconfig.IsStaff` + `perms.Resolve`；屏幕按单一权限或超管（`opensFor`）开放。控制台对应 `repo.ConsoleTools(held)` + `CanConsole`。
- 删除后需保留一个极薄的 handler：`/-/admin[/*]` → 302/301 到 `/-/console`（见 §32 映射）。

---

## 31. 可复用的共享逻辑（建议先抽出 admin 包再删）

| 逻辑 | 现位置 | 用途 |
|---|---|---|
| 上传校验/落盘 `store/freeName/cleanName/pickIcon`、`siteIcons`、`roleIcon` | `admin/upload.go` | 站点图标、登录图标、角色 SVG 图标 |
| 主题 CSS 落盘 `writeThemeCSS`、`checkTheme`、预设复制 `Assets.PresetCopy` | `admin/theme.go` | 主题增改 |
| 更新通知 `updateNotices` + `updateAction` | `admin/update.go` | 超管更新运维 |
| 邀请/认领链接 `mintLinkAs`、`pickUnclaimed`、`sendInvite`、`generatedPassword`、`joinSite`、`grantPicked` | `admin/useractions.go` | 建号、邀请、认领、激活 |
| 页面批处理 `callArticle`（进程内调 article API）、`revertTarget`、`pageEditAllowed` | `admin/pages.go` | 回退、改名、编辑、索引开关 |
| 提交者通知 `worthTelling/tellSubmitter` | `admin/ticket_notify.go`（webapi 已有一份 `ticketWorthTelling` 复制） | 举报结果通知 |
| 完整对话 `fullConversation` | `admin/report.go`；webapi 已有 `/pw-api/admin/reports/{id}/full-conversation` | 举报详情 |
| 用户活动 `userEdits/userVotes/userPosts` | `admin/useractivity.go` | 用户活动页 |
| 权限分组 `grantGroups/pageScoped` | `admin/grants.go`（控制台已有自己的 catalog 输出） | 可删 |
| DB 函数（均在 `internal/db`，可直接调用） | `AdminUsers`, `AdminUser`, `LastSeen`, `SaveAdminUser`, `CreateUser`, `CreateBot`, `CreateInvitedUser`, `CreateInviteLink`, `UnclaimedWikidotUsers`, `SetMustChangePassword`, `SetEmail`, `ResetUserVotes`, `RatedBy`, `UserPosts`, `SiteChanges`, `AdminNotes`, `AdminNoteScreens`, `OpenInviteCount`, `SetArticleIndexed`, `ArticleLog`, `Theme/SaveTheme/DeleteTheme`, `SaveSite`, `AddressCount`, `MessagesBetween` | |
| 测试可迁移 | `admin/sanction_test.go`, `userform_test.go`, `update_test.go`, `ticket_notify_test.go`, `site_identity_test.go`, `pages_test.go`, `setting_choice_test.go`, `adminlog_write_test.go` | 删包前把仍有意义的断言迁到 webapi |
| i18n | webapi 仍在用 `admin.site-bad-mode`、`admin.role-category-no-name`、`admin.site-address-conflict` 三个 key（`console_pagecats.go:273`, `console_roles.go:467`, `console_site.go:277`）；删 admin 时**不要**连带删 `admin.*` 文案，或先改名 | |
| 样式 | `wikit-admin.css` 只被 `admin.go:324` 引用，可随之删除 | |

## 32. 指向 /-/admin 的链接（删除前须改/重定向）

| 位置 | 链接 | 处理建议 |
|---|---|---|
| `frontend/entrypoints/page-login-status.tsx:103` | 用户菜单 “管理” → `/-/admin/` | 改为 `/-/console` |
| `frontend/reactive/pages/notifications/Notification.tsx:153` | 新工单/申请/举报通知 → `${base}/-/admin/{tickets|membership-applications|reports}/{id}` | 改为控制台深链；**控制台目前不支持 URL 深链**（各页无 `useParams/useSearchParams`），需先给 Tickets/Reports 加 `?id=` 打开详情 |
| `frontend/reactive/pages/console/ConsoleMember.tsx:119` | “旧版页面” `/-/admin/users/{id}` | 删除 |
| `frontend/reactive/pages/console/ConsoleThemes.tsx:126,139` | 新建/编辑主题 | 先实现 §4 |
| `frontend/reactive/pages/console/ThemeGallery.tsx:156` | 从预设复制 `/-/admin/themes/new?preset=` | 先实现 §4 |
| `frontend/reactive/pages/console/ConsoleThemes.tsx:173` | “去更新” `/-/admin/update`（当前已 404） | 先实现 §2 |
| `cmd/magnetar/main.go:461-462`, `cmd/magnetar/articles.go:222` | 路由与构造 | 换成重定向 handler |
| 注释：`internal/webapi/console.go:22`, `console_themes.go:54,121,201`, `internal/userpage/reactivepage.go:30` | 提到旧后台作为后备 | 更新注释 |
| 迁移来的维基正文（`internal/migrate/testdata/fixture.sql:4105-4108` 等示例） | 旧 Django 风格 `/-/admin/web/site/1/change/`、`/-/admin/web/supportticket/`、`/-/admin/web/membershipapplication/`、`/-/admin/web/role/` | 线上页面内容里可能也有；重定向表应兜底 `/-/admin/*` → `/-/console` |

建议重定向表（保留在一个 ~30 行的 handler 里）：
`/-/admin`→`/-/console`；`site`→`/-/console/site`；`themes*`→`/-/console/themes`；`pages*`→`/-/console/pages`；`page-categories`→`/-/console/page-categories`；`tags`,`tag-categories`→`/-/console/tags`；`users*`→`/-/console/users`；`roles`,`role-categories`→`/-/console/roles`；`invite-links`,`suspicious`→`/-/console/invites`；`forum-sections`,`forum-categories`→`/-/console/forum`；`forum-posts`→`/-/console/forum-posts`；`reports/{id}`→`/-/console/reports?id={id}`；`tickets/{id}`,`membership-applications/{id}`→`/-/console/tickets?type=…&id={id}`；`admin-log`→`/-/console/admin-log`；`login`/`logout` 保持现有跳转；其余（含 `web/...`）→`/-/console`。

## 33. 权限差异（删旧前需定夺）

1. 邀请链接创建：旧需 `manage_users` **且** `invite_members`；控制台只查 `manage_users`（`console_invites.go` create）。应补 `invite_members`。
2. 举报处理：旧/新都只需 `view_user_reports` 即可写，未分读写权限（保持一致，仅记录）。
3. 超管专属（旧）：改用户名/邮箱/超管位/看 IP、更新操作、可疑地址、完整对话——控制台除可疑地址外都没有入口。

## 34. 现存问题（顺带发现）

- `console_reports.go:228` 处理举报时把 `reply` 写成 `""`，会覆盖旧后台写过的回复。
- `ConsoleThemes.tsx:173` 的 `/-/admin/update` 是 GET，旧 handler 只接 POST，链接 404。
- `console_invites.go` 的 mint 逻辑与 `admin/useractions.go:mintLinkAs` 重复。
- 控制台无 URL 深链，通知跳转无法定位到具体工单/举报。

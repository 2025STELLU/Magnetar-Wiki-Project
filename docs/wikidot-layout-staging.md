# fmv0921：从授权的 Wikidot 源码预览版式

首页 `/major` 的 `[[module CSS]]` 会同时影响侧栏卡片；`nav:side` 的 `side-block` 标记需要与首页成对导入。用「查看源码」下载或取得有权使用的完整 UTF-8 wikitext，**不要拿“查看网页源代码”里的 HTML 代替**。保留作者声明、外部链接、include 和原样式；审核这些依赖后才考虑发布。公开页面能打开不等于有权将源码或私人修订公开。

## 1. 只检查，不写入

```sh
./magnetar import-layout -major major.txt -nav nav.txt
# 或者有权限的 wikitCLI 站点备份（已解包）：
./magnetar import-layout -archive ./export -from fmv0921
```

输出页名、正文 SHA-256、字节数、修订数，不把正文／凭据打印到日志。两页缺一、UTF-8 不合法、备份修订缺源码或明显没复制到 CSS/侧栏结构时拒绝。原始字节不改：链接、嵌套、换行和 module CSS 都不重写。两份 TXT 只代表当前版本，不能还原 Wikidot 的旧修订。备份可保留两页已有的源码版本编号、时间、注释和内容；不导入账户/私人资料、附件、主题设置、论坛或评分，不重新映射作者。导出的历史只有 WikiDot 记录在 wikitCLI 中的内容；例如仅改标签的历史条目不生成虚构的旧源码。

## 2. 在新建本地分站预演

只使用你**刚创建的临时** PostgreSQL 17 实例和数据目录。不要将分站重绑到生产地址；不要通过 SSH 转发生产数据库。命令不读取环境提供的默认 DSN，目标必须是显式的本地 IP、临时分站 slug（`-stage` 后缀）和完全匹配的 `.test` 或 `.localhost` 主机名。PostgreSQL 用户密码可通过 `PGPASSWORD` 提供，不放进命令行或日志。

```sh
# 指向你自己的临时 PostgreSQL 端口/库，以下只是示例。
DB='postgresql://smoke@127.0.0.1:55437/magnetar_stage?sslmode=disable'
STATE="$PWD/magnetar-layout-stage-state"
./magnetar createsite -data-dir "$STATE" -database "$DB" \
  -slug fmv-stage -domain fmv-stage.localhost -title '磁星版式预演' -headline '仅本地'

# 可选的目标预检：只显示目标页不存在、原文一致、需确认 SHA 或冲突。
./magnetar import-layout -major major.txt -nav nav.txt \
  -site fmv-stage -domain fmv-stage.localhost -database "$DB"

# 明确执行：两页共享一个事务，失败则均不写入。
./magnetar import-layout -major major.txt -nav nav.txt \
  -site fmv-stage -domain fmv-stage.localhost -database "$DB" -apply
```

档案模式仅导入没有同名页的新分站；遇到同名页不会拼接旧历史。TXT 模式已一致时不增加修订。若临时分站已有离线预览页，先核对目标预检给出的当前 SHA，再分别用 `-expect-major`、`-expect-nav` 允许追加各自的一版；未匹配时不会覆盖最近的编辑。预演时不要与其他编辑者并行操作。导入不改分站的首页绑定；要把 `/` 指到 `major`，只在临时分站的控制台站点设置里选择该首页。

## 3. 用真渲染器预览

```sh
./magnetar serve -dev -listen 8080 -data-dir "$STATE" -database "$DB" \
  -static-dir "$PWD/static" -sidecar /local/bin/ftml-sidecar \
  -update-auto=false -update-check=false
# 首先 http://fmv-stage.localhost:8080/major；首页绑定后再验 /。
```

浏览器开新配置或无痕窗口，禁用源站登录，不加载未经审核的外部资源。对照首页布局和侧栏卡片，在桌面／移动端核对；include、图片、字体及自定义模块须记录是否由同站提供。再确认另一个分站的相同路径未出现这两页，未知主机不命中分站。检查文件主机时仅使用自己已有的、非私密的测试文件：本地 setup 使用真实请求 Host 切分站与文件路径，隔离的 sandbox 用测试账号核验权限，不借这条指令改 Tunnel／DNS 或读取线上环境的私密页面。工具不切换 URL、DNS、Tunnel，也不会执行上线。

### 可选：文件域和沙盒域也只在本地验

在同一个临时实例启用 `MAGNETAR_SUBSITE_BASE=preview.localhost` 与 `MAGNETAR_FILES_DOMAIN=files.preview.localhost`，用本地管理员在控制台另建一个测试分站（如 `atlas`），再建保留的 `sandbox` 站点（由站点所有者按现有配置创建，不沿用生产数据）。浏览器和 curl 用真实 Host 区分路由；`--resolve` 不改 hosts 文件或 DNS：

```sh
# 先在 atlas 的公开测试页 test 通过界面上传你手写的 notes.txt。
curl --noproxy '*' --resolve files.preview.localhost:8080:127.0.0.1 \
  -i http://files.preview.localhost:8080/atlas/local--files/test/notes.txt
# 期望原样字节；无站点前缀或访问正文都应 404：
curl --noproxy '*' --resolve files.preview.localhost:8080:127.0.0.1 \
  -i http://files.preview.localhost:8080/atlas/test
curl --noproxy '*' --resolve sandbox.preview.localhost:8080:127.0.0.1 \
  -i http://sandbox.preview.localhost:8080/
# 期望沙盒自己的首页，而不是主站；站点未 seed 时可先 seed 或手建首页。
```

用两个新测试账号在两个浏览器上下文登录沙盒。甲保存 `甲用户名:layout-test`（实际用账号对应英文 slug），确认甲可读、乙和访客不可读；切换为公开后乙能读不能改。也可快速复测路由和所有权规则：`go test -tags nocgo ./internal/site ./internal/perms -run 'TestFilesHostRewrites|TestDecideSharedMedia|TestSandboxOwnership'`。

自动验收使用独立临时 PostgreSQL、真实 ftml 和 Chromium；脚本将浏览器流量限制到本地测试主机。可先不传 `--sidecar` 跑数据库/CLI，再加入渲染断言。

```sh
go build -tags nocgo -o /tmp/magnetar-layout ./cmd/magnetar
cargo build --locked --manifest-path ftml-sidecar/Cargo.toml
python tools/acceptance/wikidot_layout_stage.py --binary /tmp/magnetar-layout \
  --sidecar ftml-sidecar/target/debug/ftml-sidecar --chromium /path/to/chromium
```

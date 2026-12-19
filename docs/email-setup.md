# 磁星维基：用自己的域名发送验证码邮件

磁星维基发邮件需要一项**实际提供出站 SMTP 的服务**。网站的
`https://www.f0921.wiki`、Cloudflare Tunnel、DNS 记录、仅收件/转发的
域名邮箱都不能替代 SMTP 服务。发信域使用 `f0921.wiki`，例如
`verify@f0921.wiki`；网站依然用 `www.f0921.wiki`，两者不冲突。

## 先准备发信账号

1. 在你选择的服务商后台验证 `f0921.wiki` 和实际发件地址。使用服务商给的
   SMTP 主机、端口、用户名和 SMTP 专用密码/API 凭据（不是维基管理员密码）。
   当前实现支持 SMTP PLAIN 认证，且只会在验证过的 TLS 内发送凭据。若服务
   仅支持 OAuth/XOAUTH2，需换其允许 SMTP 专用凭据的发送方式或其他供应商。
2. 去当前**权威 DNS** 服务商按邮件服务商提供的内容加记录：发信授权 SPF、
   签名 DKIM，以及适合现网的 DMARC。SPF 根域不要新建第二条 `v=spf1`，
   应合并已有授权；确认 DKIM 签名域或 SPF 信封域与发件地址域对齐。
   不抄网上的 TXT 例值，不改已有收件 MX，除非另行迁移收件服务。
   可参阅 [Gmail 发信指南](https://support.google.com/mail/answer/81126)。
3. 服务器容器必须能解析并连接服务商的 **SMTP** 端口。网页所用
   Cloudflare Tunnel 不承担出站邮件连接。若自己的容器里缺可信根证书，
   安装发行版的 CA 证书包，不要关闭证书验证或切换明文来绕过去。

## 配置磁星维基

示例中的主机是占位符，换成邮件服务商给的 SMTP 主机。下面为 587 +
STARTTLS，隐式 TLS 通常用 465；如果服务商在其他端口用隐式 TLS，
同时设置 `implicit_tls = true`（环境变量 `EMAIL_IMPLICIT_TLS=true`）。

```toml
[mail]
engine = "smtp"
host = "smtp.provider.example"
port = 587
username = "verify@f0921.wiki"
password_file = "/var/lib/magnetar/smtp-password"
from = "磁星维基 <verify@f0921.wiki>"
use_tls = true
```

- 让密码文件只包含 SMTP 专用密码一行。放在 MCSM 工作目录或单独挂载的
  secret 路径下、由维基进程可读，权限尽量设为 `0600`。不要把密码写进
  启动命令、截图、GitHub 或带开发者日志的回报。
- 如果用 MCSM 或系统服务的环境变量，已有变量继续可用：
  `EMAIL_ENGINE`、`EMAIL_HOST`、`EMAIL_PORT`、`EMAIL_USERNAME`、
  `EMAIL_DEFAULT_FROM`、`EMAIL_USE_TLS`、`EMAIL_IMPLICIT_TLS`。
  `EMAIL_PASSWORD_FILE` 优先于 TOML 中的密码来源；旧
  `EMAIL_PASSWORD` 仍支持，但不能与环境中的 `EMAIL_PASSWORD_FILE`
  同时设置。文件里的 `password` 和 `password_file` 也二选一。
- SMTP 缺省要求 STARTTLS；465 自动使用隐式 TLS。老的匿名明文中继可显式保留，
  但不能用于账号邮件验证。无 SMTP 配置（或 `engine = "console"`）时，
  维基其余功能照常，邮箱验证不会把邮件或验证码记入日志。配置填错将关闭发信
  并给出脱敏警告，不会让维基因此停机。
- 应用设置后需要重启磁星进程以重新读取配置和密码文件。同一个 SMTP 账号由
  此磁星进程负责其各站发信，不要给不同站写同一个验证码或邮件参数。

## 如果用 Cloudflare Email Sending

这是与 Tunnel、仅收件转发的 Email Routing 分开的出站服务。按
[Cloudflare SMTP 说明](https://developers.cloudflare.com/email-service/api/send-emails/smtp/)，
无需编写 Worker；发信域须在该账号下开通 Email Sending，并使用 Cloudflare
DNS。账号里已有 Workers Paid 才值得优先复用；[免费档](https://developers.cloudflare.com/email-service/platform/pricing/)
只发给已验证的测试收件人，不能拿来开放公开注册。

```toml
[mail]
engine = "smtp"
host = "smtp.mx.cloudflare.net"
port = 465
username = "api_token"
password_file = "/var/lib/magnetar/smtp-password"
from = "磁星维基 <verify@notify.f0921.wiki>"
implicit_tls = true
```

在 Cloudflare 账号中使用仅授予 Email Sending: Edit 的 Token；将它单独写入
密码文件，不要粘贴到聊天、命令行或配置样例。该 Token 可以从匹配账号的已开通
域名发信，不与 Tunnel Token 混用。地址是示例：若一定要显示
`verify@f0921.wiki`，就要开通根域，而不是照抄子域署名。

动现有根域之前，先核对当前邮件 DNS 和其他发件服务：[开通流程](https://developers.cloudflare.com/email-service/get-started/send-emails/)
在发信域没有 DMARC 时会自动加 `p=reject`。不确定根域的其他邮件用途时，优先用独立
发信子域，并在改记录前审阅变动。这个选择不改变网站地址
`www.f0921.wiki`；验证码链接仍指向维基。配置检查通过只表示本地格式正确，
还需从 MCSM 所在主机确认 465 出站，再用获准的测试收件地址验证实际投递。

单站导出保留已经生效的邮箱绑定，但不会带走未完成的换绑、验证码或原服务器的
发信限额。导入到另一台时，需要在新站重新发起尚未完成的换绑。

## 检查与故障定位

- 可先运行 `./magnetar mail check -data-dir /var/lib/magnetar`。这只会
  检查本机配置和密码文件，不连接发信服务，也不发送邮件。

- 开发/CI 使用本地 SMTP 模拟器和测试邮箱域；没有真实收件人，不修改生产 DNS。
- 用户明确授权且发件域准备好后，可用自己控制的收件地址验证一次：收件头里的
  From 域应是 `f0921.wiki`，并检查 SPF/DKIM/DMARC 对齐。供应商 SMTP 接受
  只代表它已经入队，不代表某个邮箱已投递，要看收件箱和供应商的投递状态。
- 如果提示 SMTP 没有 STARTTLS，确认 587 和 465 没配反；如果提示 TLS 验证失败，
  核对 SMTP 主机名、证书链、容器时间和 CA，而不是关掉验证。认证失败则核对
  服务商的 SMTP 账号/专用密码及权限。
- `go test ./internal/mail` 跑的是 loopback TLS 夹具，不读取真实凭据。

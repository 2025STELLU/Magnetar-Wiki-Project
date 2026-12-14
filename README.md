# Magnetar-Wiki-Project
Magnetar Wiki Project.

[页面编辑权限](docs/page-permissions.md)

[子域名分站](docs/subsites.md)

## Docker 与反向代理

- 通过容器环境变量 `MAGNETAR_LISTEN` 设置 HTTP 监听地址，`MAGNETAR_TRUSTED_PROXIES` 只填实际反向代理的 IP 或专用 CIDR，用逗号分隔，不支持域名。使用 Compose 时，写入 `services.magnetar.environment`。优先级：命令行 > 非空环境变量 > `magnetar.toml` 的 `[server]` 配置 > 程序默认值。要清空继承的代理白名单，用 `-trusted-proxies=`。
- 镜像预设 `MAGNETAR_LISTEN=:8080`；要用配置文件中的 `listen`，请将该变量设为空字符串。改端口时同步修改端口映射。将持久卷挂载到 `/data` 或 `MAGNETAR_DATA_DIR` 指定的目录，单独持久化 PostgreSQL，用 `MAGNETAR_DATABASE_PASSWORD_FILE` 指向只读密码文件。

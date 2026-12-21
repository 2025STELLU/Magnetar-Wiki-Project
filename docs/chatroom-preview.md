# 磁星维基聊天室：实验分支

聊天室原型在 [`experiment/chatroom-preview`](https://github.com/2025STELLU/Magnetar-Wiki-Project/tree/experiment/chatroom-preview)，对应 [`4e3a487`](https://github.com/2025STELLU/Magnetar-Wiki-Project/commit/4e3a487d015d1b16757f7cd15d10c5bc8d2f0d56)，基于主线 `c73e9cc`。**没有合并进 main，也没有部署或发布安装包。** main 仅保留本说明。

## 有什么

- 管理员默认可建群，也能通过站点权限矩阵单独授予 `create_chat_rooms`，不必把成员提为管理员。
- 可设独立群密码。解锁只对当前登录会话生效；它不是账号二次验证，也不是端到端加密。
- 消息实时更新，断线后按消息 ID 补拉。同一账号在同一房间 10 秒最多发 5 条、30 秒内相同内容最多发 2 次。

## 本地试用

```sh
git fetch origin experiment/chatroom-preview
git switch --track origin/experiment/chatroom-preview
```

按仓库说明构建，使用独立测试数据目录和一次性 PostgreSQL 测试库。设置 `MAGNETAR_CHAT_PREVIEW=1`，以 `serve -dev` 启动后访问 `/-/chat`。两项缺一不可。不要连接生产数据库：分支包含迁移 0041、0042，关掉预览不等于撤销迁移。

详见[预览协议与接口](https://github.com/2025STELLU/Magnetar-Wiki-Project/blob/4e3a487d015d1b16757f7cd15d10c5bc8d2f0d56/docs/chat-prototype-api.md)和[双会话验收脚本](https://github.com/2025STELLU/Magnetar-Wiki-Project/blob/4e3a487d015d1b16757f7cd15d10c5bc8d2f0d56/tools/acceptance/chat_room.py)。原型已用本地独立浏览器会话及双服务进程验证建群权限、群口令、消息收发和刷屏限制；未做公网压测，也没有聊天室举报或历史保留策略。不建议直接部署为公共聊天室。

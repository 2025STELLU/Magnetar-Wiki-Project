# 磁星维基：社区界面参考

参考的是操作流程，不移植 Fandom 的界面资产，也不加载 MediaWiki 的 PHP 扩展。页面、修订、讨论和权限仍由磁星自身维护。

| 参考 | 磁星的做法 |
| --- | --- |
| [Fandom 管理后台](https://community.fandom.com/wiki/Help:Admin_Dashboard) / [MediaWiki 特殊页面](https://www.mediawiki.org/wiki/Help:Special_pages) | 工作台按任务组织已有入口；未实现的能力不显示成可点按钮 |
| [WikiEditor](https://www.mediawiki.org/wiki/Help:Extension:WikiEditor) | 常用操作常驻，进阶操作分组；按钮插入 FTML，而不是 MediaWiki 的标记 |
| [DiscussionTools](https://www.mediawiki.org/wiki/Extension:DiscussionTools) | 把继续讨论的动作放到读者正在阅读的位置，保留已有文章讨论或论坛入口 |
| [Thanks](https://www.mediawiki.org/wiki/Extension:Thanks) | 感谢针对一条修订，不改变文章评分 |
| [Fandom 留言墙](https://community.fandom.com/wiki/Help:Message_Wall) / [Fandom 博客](https://community.fandom.com/wiki/Help:Blogs) | 留言属于个人主页的公开互动；博客沿用网站内容与修订体系 |

## 后续可考虑

- [Page Forms](https://www.mediawiki.org/wiki/Extension:Page_Forms)：为人物、地点、档案等固定格式提供建页表单。磁星可从「模板＋字段校验」做起，保留原始 FTML 编辑入口。
- [UploadWizard](https://www.mediawiki.org/wiki/Extension:UploadWizard)：把选文件、填写来源和确认许可拆成步骤。适合将来做媒体库，不必让普通页面额外加载上传客户端。

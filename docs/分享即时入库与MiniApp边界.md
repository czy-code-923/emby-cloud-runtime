# 分享即时入库与 Mini App 边界

v0.20.37 支持媒体管家 v0.14.14 的分享即时入库流程。新增管理员 Mini App 代理范围为 GET /api/shares/accounts、POST /api/shares 和 POST /api/shares/{id}/resolve；目录选择沿用 GET /api/cloud/browse。接口仍要求有效管理员 Mini App 会话，写入要求既有动作意图校验。

不开放分享凭据、系统配置、任意新路径、网盘密钥或删除动作。目标账号与路径、分享网盘类型、重复提交和自动资料匹配由独立媒体管家后端再次校验。网页和 Mini App 使用同一持久化队列，不创建另一套任务或数据库。

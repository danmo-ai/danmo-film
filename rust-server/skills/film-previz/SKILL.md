# film-previz

工作台「生成白模」提交本技能。一次会话只处理当前镜头组。Film 已经 prepare 交接包，并在技能返回后复核、入库和绑定。

## 步骤

1. 调用 `previz.handoff`，确认当前 `group_id`。
2. 读取 `shots/<group_id>/shot_config.json`。以锁定的 `spatial` 和 `previz_prompt` 为准。
3. 调用 `previz.render`。不改机位、焦距、站位、时长或 SceneSpace。
4. 把渲染结果写入 `shots/<group_id>/validation.json`：`group_id`、帧数、fps、分辨率、时长、投影结果、静态机位 YAVG。锁定机位和构图文案冲突时，写明投影数值。
5. 再调用一次 `previz.handoff`。当前组消失或蓝图已不是批准状态时停止，不把旧 clip 当成当前白模。

## 约定

- 米制 Z-up，`sensor_fit=HORIZONTAL`，剖切墙，1.75 m 直立替身。
- 一个 group 是一个连续机位。
- 已建成的共享世界只读。无世界时只使用本集 SceneSpace 临时场景。
- 不改故事、人物外观或已有审批。
- 不绑定 guide，不批准，不 accept，不提交付费生成。绑定不等于验收。

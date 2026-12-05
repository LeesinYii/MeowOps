# 知识库第二期 M1 实施计划

**Goal:** 让知识库自己长出概念页：读素材、选题、写整页、按标准机械门槛判、落 `drafts/`，并把这一轮读了什么、写了什么、花了多少 token 记成可读的记录。

**Architecture:** `internal/wiki` 扩出 `drafts/` 这一层与机械门槛（纯函数，可单测）；新增 `internal/wikiloop` 负责一轮的形状（抽取 → 选题 → 写作 → 门槛 → 记录），通过一个只有 `Complete` 一方法的 `Model` 接口调模型，因此整条链路可以对着脚本化答案测试，不需要 provider、网络和花钱。

**Tech Stack:** Go 1.26、`internal/ai/llm`（provider 适配）、既有 headless workbench 测试。

**Spec:** `docs/specs/006-wiki-loop/spec.md`

## Global Constraints

- `sources/` 只读；`concepts/` 的写入是整页重写，不做追加。
- 同一页永不并行写；不同页之间也不并行（M1 串行到底，先要可解释，再要快）。
- 每一轮必须留下 `.wiki/rounds/NNNN.json`，写明输入、产物、门槛结果与 token 账单。
- 模型的回答读不懂时重试一次；仍读不懂就保存原文到 `.wiki/rejected/` 并记失败，不许静默跳过。
- 机械门槛之外的事（溯源、信息增益）不做假装：那是评审 agent 的活，M1 不评。
- 阈值口径统一为百分制 80。

## Review Focus

- 只有 1 篇素材支撑的候选，无论模型怎么说，都不许写成页。
- 未变的素材不重复读、不重复付费；第二轮读不到新素材时要明说，不许静默成功。
- 预算耗尽时停在原处并说清楚，不许截断成「好像跑完了」。
- 草稿不进索引、不进搜索、不计入首页的库篇数。
- 页面链接按库内绝对路径解析，草稿与概念页同深度，不因目录不同而断链。

### Task 1: drafts 这一层（完成）

**Files:** `internal/wiki/bundle.go`、`internal/wiki/drafts.go`、`internal/wiki/standard_test.go`

- `DirDrafts = "drafts"`，`Open` 时创建；**不进 `pageDirs`**，因此不进索引、不进搜索、不计入 `Stats`。
- `WriteDraft(slug, page)`：slug 由调用方给（人要读得懂），不可用时回退到哈希名。
- `Promote(rel)`：先写 `concepts/` 再删草稿，失败也不会两头空；晋升保留草稿的文件名，链接不断。
- `SlugFor`：只保留 a-z0-9 与单个连字符；中文标题返回空，交给回退。

### Task 2: 机械门槛（完成）

**Files:** `internal/wiki/standard.go`、`internal/wiki/page.go`

`Bundle.CheckDraft(page) []Problem` 判五件事，规则名与标准对应：

| Rule | 判什么 |
|---|---|
| `shape` | type 是 Concept、有标题、confidence 在四个合法值里、五个固定小节齐、「一句话」在 |
| `sources` | `sources` ≥ 2，且每条指向的文件真实存在 |
| `citations` | 正文里对每个 source 都有链接（只写 frontmatter 不算引用） |
| `links` | 无断链、无自链接 |
| `length` | 300 到 1200 字（按字符数） |

`Confidence.known()` 加在 `page.go`：标准文档里写的 `single-source` 不是 bundle 的词表，闸门要拒，不能放过。

### Task 3: 一轮的形状（完成）

**Files:** `internal/wikiloop/{doc,model,prompt,round,report}.go`、`internal/wikiloop/round_test.go`

- `Run(ctx, Config)`：取未读素材（按内容 sha256 判）→ 抽取（每篇一次）→ 选题（一次）→ 写作（每页一次）→ 机械门槛 → 落 `drafts/` → 写轮次记录。
- `Config.Budget` 卡 token；`Config.MaxTasks` 卡页数；`Config.PromoteOnMechanical` 默认关，M2 有评分后再开。
- `ProviderModel` 把 `llm.Provider` 的流收成一次问答，只取文本与 usage；工具调用一律忽略（这些提示词不要工具）。
- 提示词三段：抽取要求 quote 逐字来自原文；选题要求每任务至少 2 篇素材；写作给出固定骨架与「引用用库内绝对路径」。

### Task 4: 阈值口径与 config（完成）

**Files:** `internal/wiki/config_template.yaml`、`docs/wiki-standard.md`、`internal/wiki/standard_test.go`

- `threshold: 8.5` → `80`；`scale` 换算成百分制（clean 100 / minor 80 / moderate 60 / serious 30 / fatal 0）。
- `wiki-standard.md` 的 `confidence: single-source` 改成 bundle 的词表 `unverified`。
- 两条护栏钉住这件事：配置里的五维权重必须合计 100、阈值必须是 80；标准文档里出现的每个 `confidence` 值必须是 `CheckDraft` 认的四个之一。文档与代码分叉过一次，靠人记不住。

### Task 5: 界面入口（完成）

**Files:** `internal/workbench/{wiki_round.go,wiki_round_test.go,wiki_home.go,wiki_page.go,hit_ids.go}`、`internal/wikiloop/report.go`

- 首页加「跑一轮」文字按钮，与「重建索引」「检查断链」同级；运行中同一个按钮变「停止」（`hitWikiRound`）。
- 一轮跑在窗口线程之外，进度与结果经 channel 回传，由 paint 收（与微信取素材同形）；进度回调触发重绘但不高于每秒一次。
- 按钮下面一行小字：运行中是「正在写 xxx.md · 12 秒」，结束后是 `Report.Summary()` 加草稿位置；没有模型时是「到设置 → AI 配一个」。这一行同时承担「收进来 / 重建索引 / 检查断链」的结果反馈——首页此前对这些动作没有任何反馈。
- `wikiloop.LastRound(bundle)` 读 `.wiki/rounds/` 里编号最大的记录，页面打开时就显示上一轮摘要，不必翻文件。
- `Report.Wrote()` 把「写了几页、几页过门槛」抽出来，摘要与界面用同一个数。

### Task 6: 五维评分（完成）

**Files:** `internal/wiki/score.go`、`internal/wiki/score_test.go`、`internal/wiki/page.go`

- 四个能算的维度由程序算：引用完整（断链 0 得 15，两条有效库内链接得 10）、信息增益、不重复（标题或首段双字窗口重合 >0.8 就标记应合并）、格式（五项各 2 分）。
- 信息增益按**句**算：同一句里引了两篇以上素材的才算有增益，占实质句 ≥40% 拿满。标准原文按字数比，会被长文刷分，已同步改文档。
- 溯源交给评审，六条结论：found / paraphrased 算找到，missing 每条扣 5，invented 直接把溯源清零并否决整页。评审少返回的条目算 missing，沉默不算通过。
- 分数统一折算成百分制再乘 `wiki.yaml` 的权重，权重合计不为 100 时按比例缩放；阈值默认 80，配置坏了回退标准值，不许靠坏配置把闸门打开。
- frontmatter 增加 `score` / `round` / `reviewed_by` 三个可选字段，只有真评审过的页才写。

### Task 7: 评审与晋升闸门（完成）

**Files:** `internal/wikiloop/{review.go,review_test.go,round.go,report.go}`

- 评审另发一次 prompt，只给页面正文 + 它引用的素材原文 + 从页面抽出的六条结论，**不给写手的提示词、候选断言或推理**。六条结论由程序从页面抽，模型只能改判 verdict。
- 评审回答读不懂时重试一次，仍读不懂把原文存 `.wiki/rejected/` 并记失败。
- 机械门槛与评分都过才晋升；写入分数到草稿后再 `Promote`，链接文件名不变。
- 本批失败超过三分之一（`failed*3 > sources+tasks`）：整轮不晋升，每页标出held原因，报告写明比例。
- 捏造与「同一概念连续两轮没过」记红旗；首页摘要显示红旗数。
- 晋升不留半页：先写 `concepts/`，成功后再删 `drafts/`。

### Task 8: 批次提交（完成）

**Files:** `internal/wikiloop/git.go`

- 一轮结束做一次 `git commit`，只暂存这一轮写过的文件（晋升页或草稿、`index.md`、本轮报告），不碰读者仓库里别的暂存内容。
- 知识库不在 git 仓库里、git 不可用、没有改动：都跳过并写清原因，不当失败。
- 提交哈希写回 `.wiki/rounds/NNNN.json`，报告落盘后才提交，提交后再把哈希补写一次。

### Task 9: 窗口接线（完成）

**Files:** `internal/workbench/wiki_round.go`、`internal/workbench/wiki_round_test.go`

- 「跑一轮」默认开评审（`Reviewer` 写当前模型名）与提交；进度行增加「正在对照原文评审」；报告摘要带评审页数、晋升页数、留存草稿数与红旗数。
- 测试里的假 provider 也回答评审问题，验证窗口确实发了第二次调用。

### Task 10: 真实跑一轮（待做，需要 provider）

- 前置：在「设置 → AI」配一个 provider（本机 `ai.db` 目前是空的）。
- 5 篇真实素材，人工抽看 5 页，记录耗时与 token 账单，把数字写回本计划与 `docs/wiki.md`。

## 验收（M2）

- `go test ./internal/wiki/ ./internal/wikiloop/` 全绿；四条程序维度各有正反例，捏造否决、批量停放、连续失败红旗、git 提交都有测试。
- 评审拿不到写手提示词有测试断言。
- 窗口跑一轮的测试验证评审调用确实发生。
- 真实跑一轮的验收（分数分布、溯源失败类型、晋升页断链为 0）仍需 provider 与素材。

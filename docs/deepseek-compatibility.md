# DeepSeek 官方 API 接入

RelayPine 把 DeepSeek 官方 API 当作官方上游：一把 DeepSeek Key 同时提供 OpenAI 格式（Chat Completions、Responses）和 Anthropic 格式（Messages、count_tokens），一个 DeepSeek 模型在 `/openai/v1` 和 `/anthropic/v1` 上使用同一个模型 ID，一次访问 Key 授权覆盖两种格式。价格按 DeepSeek 的高峰与空闲时段计费。接口的完整规则见 [HTTP 契约](../contracts/http.md) 的 “DeepSeek official API” 一节；本文说明配置方法、行为差异和运维步骤。

除下述百炼通道外，DeepSeek 模型由 DeepSeek 处理请求，DeepSeek 在中华人民共和国境内按其条款与隐私政策处理数据（见 [合规](#合规)）。RelayPine 与 DeepSeek 没有合作关系，名称只用于标识支持的 API。

## 管理员配置

1. **Upstreams**：网关启动时自动创建 “DeepSeek official” 上游（ID `deepseek-official`，提供商 `deepseek`），已有该 ID 的记录时不覆盖。DeepSeek 上游的地址固定为 `https://api.deepseek.com`（OpenAI 格式）和 `https://api.deepseek.com/anthropic`（Anthropic 格式），两者都用 Bearer 认证，保存时忽略填写的地址和认证方式。允许模型列表留空或填 `*` 时可服务所有 DeepSeek 模型；DeepSeek 上游不承接其他模型。可以按账户再建 DeepSeek 上游，ID `deepseek-official` 保留给 DeepSeek。已保存上游的提供商不能修改（409 `endpoint_provider_locked`）。
2. **Credentials**：在 DeepSeek official 下添加 Key，建议使用 RelayPine 专用的 DeepSeek 账户，最好以美元充值。点击验证只调用免费的 `GET https://api.deepseek.com/v1/models` 和 `GET https://api.deepseek.com/user/balance`，显示每个模型的最大输出、上下文窗口和是否支持图片，以及账户余额；DeepSeek 拒绝 Key 时返回 400 `upstream_key_rejected`。默认限额为 RPM 10,000、TPM 100,000,000、并发 10，不设额度组（见 [限额](#限额额度组与错误)）。DeepSeek Key 没有 Anthropic 工作区。
3. **Models & rates**：选择 **Import from upstream**，选中 DeepSeek Key，勾选 `deepseek-flash`、`deepseek-v4-pro`，**Review prices** 会显示 DeepSeek 参考价（高峰价与空闲价）、最大输出 393,216，然后导入。DeepSeek 模型的 ID 和名称都不能以其他厂商的模型名开头（不区分大小写：`claude`、`anthropic`、`gpt`、`chatgpt`、`codex`、`o` 加数字，400 `model_vendor_name_mismatch`）；上游 ID 必须匹配 `^deepseek-[a-z0-9][a-z0-9.-]{0,62}$`。
4. Upstreams 的凭据表显示每个 DeepSeek 账户的余额（各币种的原始金额，每分钟最多读取一次，点刷新会重新读取）。余额只用于显示，不参与预算、选路或停用。

**旧的兼容上游。** 提供商为 `openai` 或 `anthropic`、地址指向 `api.deepseek.com` 的上游（任意大小写、端口和路径）不能保存为启用状态（400 `deepseek_host_requires_preset`），控制台在这类上游旁标出 “Migrate to DeepSeek official”。迁移方法：在 DeepSeek official 下添加同一账户的 Key，把模型重新导入为 DeepSeek 模型，再停用旧上游。旧上游在停用前仍按 DeepSeek 路线的规则转发，只能承接 `deepseek-*` 上游模型，因为 DeepSeek 会用自家模型回答 `claude-*` 等名称。

## Flash 双上游

1. 在管理端启用 DeepSeek 的 `deepseek-flash`，公开 ID 和上游 ID 保持一致。如需视觉输入，启用 `text,image`。官方 Key 可单独使用。
2. 在上游管理添加 API 地址，选择“阿里云百炼（北京）”，填入工作空间完整的 `https://ws-….cn-beijing.maas.aliyuncs.com/apps/anthropic` 地址。保存后单独添加该工作空间的 Key，点击验证会用固定的 ping 调用 `count_tokens`。认证固定为 Bearer，实际模型为 `deepseek-v4.1-flash-1017`。根据实际配额调整每分钟 Token 数和配额组，百炼默认 10 万 TPM 可能不足以处理长会话。停用这条通道时关闭对应地址或密钥。
3. Claude Code 使用 `https://relaypine.com/anthropic` 和 `deepseek-flash`。只有 Messages 和 count_tokens 会选用百炼，两个 OpenAI 接口始终只用官方。两条通道的客户计费都采用同一模型价格，网关记录的百炼成本也是按该模型费率估算，实际费用以供应商账单为准。
4. 默认在有容量的 DeepSeek 官方和百炼两家主厂商间轮转，再按配置策略和优先级选择厂商内的密钥。仅当请求携带 `X-Relaypine-Sticky: true` 时才启用会话绑定，新会话同分时按会话散列分配。网关先取 `X-Claude-Code-Session-Id`，再取 `metadata.user_id` 中的 JSON 字段 `session_id` 或旧格式的 `_session_` 后缀。缺少会话标识时按访问密钥和模型复用。Redis 在租户、项目和访问密钥范围内保存摘要，两小时无请求后过期。首次发送前即绑定厂商。切换后优先使用新通道。已输出或处理结果不明的请求不会重发。两家缓存独立，切换后的首次请求可能是冷缓存。
5. 用相同会话连续发送相同长前缀，查看请求详情中的服务方、上游密钥和缓存读取量。Anthropic 缓存命中占比用 `cache_read_input_tokens / (input_tokens + cache_creation_input_tokens + cache_read_input_tokens)`，分母为零时跳过。OpenAI 的 `prompt_tokens` 已含缓存。按会话、供应商分别核对，排除 count_tokens。
6. 在隔离测试 Redis 上设置 `REDIS_TEST_ADDR`，进入 `services/gateway` 后运行 `go test -race -count=1 ./internal/relay -run 'TestFlash|TestBailian'`，覆盖双会话选路、流式缓存统计、拒绝和容量降级、模型与主机隔离、多图边界。测试全部使用合成凭据。

### 默认按厂商轮转

未启用会话绑定的 Flash Messages 与 count_tokens 共用全站轮次。两家主厂商都有容量时按次交替，即使两侧的可用密钥数量、RPM、TPM 和预算不同。每次只将轮到的厂商中排名最高的可用密钥移到首位。厂商内部仍按配置策略选路，例如 `least_load` 优先选择负载比例最低的密钥，比例相同时优先级较高者优先。

禁用、冷却、容量已满或不足以预留费用的通道不会被优先选中。只有一家可用、启用 Sticky 或使用其他协议和模型时，不消耗普通轮次。网关通过 Redis 原子计数共享轮次，计数失败时使用本地计数器。实际转发前仍须通过限流和费用预留，拒绝后的安全切换不会额外消耗普通轮次。其他客户端的普通请求也占用轮次，因此单个客户端不一定观察到严格交替。

### 按请求启用会话绑定

在 Claude Code 的 `ANTHROPIC_CUSTOM_HEADERS` 中按行加入下面两项。只对 `deepseek-flash` 的 Anthropic Messages 和 count_tokens 生效，上游收不到这两个请求头。

```http
X-Relaypine-Sticky: true
X-Relaypine-Sticky-Max-Wait-Seconds: 180
```

省略第一项或设为 `false` 时按普通路由处理，不读写已有的会话绑定。开启后第二项为 0 到 3600 的整数秒，缺省为 180。0 允许在安全的前提下立即切换。正数从首次已知故障计时，每次调用按自己的设置判断。网关不会阻塞单个请求等待整个窗口，客户端可在收到可重试错误后按提示重试。非法或重复的有效设置会返回 400。

### 切换厂商的条件

- 短暂故障可在同一厂商内改用其他可用密钥。没有可用线路时，未发送或已明确拒绝的请求返回带 `Retry-After` 的错误，通常为 429 或 503。已发送且结果不明的请求不会重放，流已开始时会收到 SSE 错误事件。
- 各副本通过 Redis 共享同一上游密钥的故障记录。相邻故障间隔最多 75 秒，跨度达到指定等待时间（默认 180 秒）时必须再次确认故障。成功会清零，单次失败后空等三分钟不生效。跨厂商切换前会原子复核原绑定及最新记录。最近一次确认仅在 15 秒内有效，以便已发出且结果不明的请求只影响下一次新请求。普通限流、鉴权失败、工作空间配额及临时预留不等于余额耗尽。本地限流和冷却不计入故障次数。
- 允许立即切换的信号包括 [DeepSeek 官方 402](https://api-docs.deepseek.com/quick_start/error_codes)、[百炼 Arrearage](https://help.aliyun.com/zh/model-studio/error-code-start) 及上游密钥已结算支出达到预算上限。对外响应不返回供应商余额或密钥。
- 在隔离 Redis 上运行 `go test -race -count=1 ./internal/relay -run 'TestFlash(Rotation|Opt|Window|Concurrent|Budget|OutOfFunds|Sticky|Sent)'` 可验证不同配额下的厂商轮转、跨副本轮次、可选请求头、等待时间隔离、首次失败、空白期、恢复、179 秒和 180 秒边界、跨副本并发绑定、余额与限流，以及发送结果不明时的处理。

### 百炼流式计量与等待时间

百炼的 `message_start` 可能只提供尚未拆分缓存的输入估算。网关将这类初始事件的 `input_tokens` 显示为 0，完整的 `message_delta` 会替换预估并给出输入、缓存读取、缓存创建及输出的最终计数。只有初始估算时不会按估算向客户扣款。例如起始预估 1740、结束输入 23、缓存读取 1664 时，合计输入为 1687。

直连通道按供应商和工作空间主机复用连接，代理通道独立建连。百炼流式请求上传完毕后，若 45 秒仍未收到有效的 `message_start`，网关会终止等待。心跳、ping 和响应头均不能重置这个期限。已发送且结果不明的请求不会自动重发。流开始后按 3 分钟有效事件空闲超时处理。临时连接故障会使该密钥短暂退出候选。

排查慢请求时可按请求 ID 查找 `Flash upstream timing`。日志仅记录失败或转发用时至少 3 秒的尝试。各时间均为从本次尝试开始计算的毫秒数。`connected_ms` 表示拿到连接，`written_ms` 表示写完上游请求，`first_byte_ms` 表示收到上游响应首字节，`headers_ms` 表示读完响应头，`message_start_ms` 用于百炼首条有效消息，`attempt_ms` 为本次尝试总耗时。0 表示不足 1 毫秒或事件未发生。请求列表的 `latency_ms` 还涵盖多次尝试，起点是首次成功预留之后，终点在结算和正文留存之前。

## 客户端接入

| SDK | base URL | 接口 |
| --- | --- | --- |
| OpenAI SDK | `https://relaypine.com/openai/v1` | Chat Completions、Responses（仅创建） |
| Anthropic SDK | `https://relaypine.com/anthropic` | Messages、count_tokens |

使用 RelayPine 访问 Key（`rp_live_…`）。两个 `/v1/models` 列表都会列出 DeepSeek 模型，`owned_by` 为 `deepseek`。不带 `/v1` 的路径（`/openai/chat/completions`、`/openai/responses`、`/openai/responses/{id}`、`/openai/models`、`/anthropic/messages`、`/anthropic/messages/count_tokens`、`/anthropic/models`）按对应的 `/v1` 路径处理，请求记录中也是 `/v1` 路径，所以把 DeepSeek 的 base URL 换成 `https://relaypine.com/openai` 也可以。Anthropic SDK 的 `?beta=true` 只在 Messages 和 count_tokens 的 POST 上接受（见 [Anthropic 格式](#anthropic-格式)）。

## 各接口的支持范围

| 接口 | 支持 | 注意 |
| --- | --- | --- |
| Chat Completions | `thinking`、`reasoning_effort`、函数工具、`tool_choice`、`response_format`、`stop`、`logprobs`、`top_logprobs`、`temperature`、`top_p`、`latest_reminder` 消息、assistant 的 `reasoning_content`；JSON 与流式 | 只向 DeepSeek 发送 `max_tokens`（客户端的 `max_completion_tokens` 会被改名，两者同时出现仍为 400）；非流式请求去掉 `stream_options`，流式请求强制 `include_usage:true`。对话前缀续写（assistant 的 `prefix`）需要 DeepSeek 的 `/beta` 地址，RelayPine 不使用该地址，因此不可用 |
| Responses | 创建（JSON 与流式）；`store`（DeepSeek 返回 `store:false`）、`include`、`metadata`、`truncation`、`text`、`reasoning`、`parallel_tool_calls`、`max_tool_calls`、`prompt_cache_key`；`function`、`custom` 工具，只含 `function` 工具的 `namespace` 工具（Codex 的多 Agent 工具）；客户端执行的 `{"type":"tool_search","execution":"client"}` 及其 `tool_search_call`、`tool_search_output` | 无状态：`previous_response_id` 被拒绝，`GET` / `DELETE /openai/v1/responses/{id}` 返回 404；续接时把之前的输出项（包括 reasoning 项）放进 `input`，内容中的 `encrypted_content` 都在转发前去掉（工具调用的 `arguments` 和 `input`、`cache_control` 以及工具定义内的原样转发） |
| Messages | `thinking`（任意 `budget_tokens`）、`output_config`、`top_k`、`cache_control.ttl:"1h"`、`tool_reference` 与 `tool_addition` 块；任何格式正确的 `anthropic-beta` 都接受后丢弃 | `context_management` 接受后在转发前去掉；工作区头和 beta 头从不发给 DeepSeek |
| count_tokens | 转发到 `https://api.deepseek.com/anthropic/v1/messages/count_tokens` | 不预留、不向客户收费；上游成本记为零（若确认 DeepSeek 对其计费，改为按输入价记录成本） |

对 DeepSeek 模型，以下请求在预留和转发前返回 400 `invalid_request_error`，消息原文如下：

| 触发 | 消息 |
| --- | --- |
| Responses 的 `previous_response_id` 不为 `null` | `previous_response_id is not supported for DeepSeek models: DeepSeek's Responses API is stateless and would silently ignore it. Send the earlier output items, including reasoning items, in input.` |
| Responses 的实时联网搜索工具（`web_search*`，`external_web_access` 不为 `false`） | `Live web search is not available for DeepSeek models through RelayPine: DeepSeek ignores max_tool_calls and bills search results as input, so the request's cost cannot be bounded. In Codex set web_search = "disabled" or "cached".` |
| Responses 的 `image_generation` 工具 | `The image generation tool is not supported for DeepSeek models: DeepSeek does not generate images.` |
| 任一接口上类型以 `deepseek_` 开头或为 `web_search_` 加 8 位日期的工具 | `DeepSeek's server-side web tools are not supported: the searches and the results they add to the input cannot be bounded. In Claude Code, deny the WebSearch tool in settings.json.` |
| `safety_check` 不是缺省、`null` 或 `{"level":"low"}` | `safety_check is not supported for DeepSeek models: with it DeepSeek limits output per inference step, so the request's cost cannot be bounded. Omit it or send {"level":"low"}.` |
| `title` 不是缺省、`null` 或 `{"enabled":false}` | `title is not supported for DeepSeek models: with it DeepSeek limits output per inference step, so the request's cost cannot be bounded. Omit it or send {"enabled":false}.` |
| `service_tier:"flex"` | `DeepSeek models have no Flex processing tier. Omit service_tier or send "default".` |
| Messages / count_tokens 的 `metadata` 既不是对象也不是 `null` | `metadata must be an object.` |
| 用户字段不是字符串（Chat `user_id`、`safety_identifier`、`user`；Responses `user`、`safety_identifier`、`user_id`；Messages `metadata.user_id`、`user_id`） | `<field> must be a string` |
| Responses 的 `tool_search` 工具的 `execution` 不是 `client`（包括缺省） | `Server-side tool search is not supported for DeepSeek models: DeepSeek runs tool search only on the client. Send {"type":"tool_search","execution":"client"} and return the tools found in a tool_search_output item.` |
| `encrypted_content` 不是不超过 65,536 字节的字符串 | `encrypted_content must be a string of at most 65,536 bytes` |

Codex 默认的缓存模式联网搜索工具（`external_web_access:false`）不会被拒绝，而是在转发前移除，计入请求用量的 `tools_removed`；移除后 `tools` 为空时，整个字段不再发送。`tool_search` 工具只在 Responses 上接受，Chat Completions 和 Messages 上的 `tool_search` 工具按内置工具拒绝（`built-in tools are not supported`）。Codex 以 `namespace` 工具（`{"type":"namespace","name":…,"tools":[…]}`）发送多 Agent 协作工具：在 `/openai/v1/responses` 上，内部全是 `function` 工具的 `namespace` 被接受并原样转发，所有模型都如此，`namespace` 本身和其中每个工具按顶层函数工具检查（带 `server_label` 时返回 400 “remote tools are not supported”，一小时的 `cache_control` 只有 DeepSeek 模型接受），工具的定义不检查；内部含其他类型工具的 `namespace`，以及 Chat Completions 和 Messages 上的 `namespace`，仍按内置工具拒绝。其他拒绝规则（输出上限、`n`、内置工具、2 MiB 请求体等）与其他模型相同。通过这些检查后，网关缺少租户隔离密钥时返回 503（见 [租户隔离](#租户隔离)），内容审核暂停中的工作空间收到 429（见 [内容审核](#内容审核)）。

## 价格与计价时段

参考价来自 DeepSeek 价格页 `https://api-docs.deepseek.com/quick_start/pricing.md`（不带凭据、拒绝重定向、最大 1 MiB），只读取 `## Model Details` 到 `## Search & Fetch API Pricing` 之间的表格。售价与成本价都等于 DeepSeek 的美元价格：

| 模型 | 时段 | 未命中缓存输入 | 命中缓存输入 | 缓存写入 | 输出 |
| --- | --- | --- | --- | --- | --- |
| deepseek-flash | 高峰 | $0.30 | $0.006 | $0.30 | $1.20 |
| deepseek-flash | 空闲 | $0.15 | $0.003 | $0.15 | $0.60 |
| deepseek-v4-pro | 高峰 | $1.32 | $0.044 | $1.32 | $3.96 |
| deepseek-v4-pro | 空闲 | $0.66 | $0.022 | $0.66 | $1.98 |

单位为每百万 Token，取自 2026-11-30 的价格页；以导入预览显示的价格为准。用量对应关系：未命中缓存的输入按输入价；`prompt_tokens_details.cached_tokens`（没有时用 `prompt_cache_hit_tokens`）和 `cache_read_input_tokens` 按命中缓存价；`cache_creation_input_tokens` 按未命中缓存价（DeepSeek 没有单独的缓存写入价）；输出（含推理 Token）按输出价。DeepSeek 没有长上下文价格档，DeepSeek 模型不能设置 `long_context`。

**计价时段。** 模型的标准费率就是高峰价，空闲价为一半，记录在模型的 `off_peak` 中。高峰时段为周一至周五 UTC 01:00:00–04:00:00 与 06:00:00–10:00:00（北京时间 9:00–12:00、14:00–18:00），两端都算高峰。请求从网关收到它之前一分钟到网关计价之后一分钟，只要有任一时刻落在高峰时段内，就按高峰价结算；两者相隔超过 24 小时也按高峰价。请求记录的 `usage.price_period` 为 `peak` 或 `off_peak`，账本说明为 “API usage settlement at DeepSeek peak rates” 或 “… off-peak rates”。

**节假日。** 高峰日是周一至周五中除中国法定节假日以外的日子。法定节假日为：1 月 1 日；春节的除夕和正月初一至初三；清明、端午、中秋各一天；5 月 1–2 日；10 月 1–3 日。周六、周日全天为空闲时段，调休上班日也一样。节假日期间不属于法定节假日的工作日调休放假日（例如 2026-02-20、2027-02-09 至 02-12）按高峰日计价：DeepSeek 的中文说明只把法定节假日列为全天空闲，英文说明没有明确这些日子，按高峰计价可保证记录的成本不低于 DeepSeek 的账单。农历节假日日期来自经核实的数据，当前覆盖到 2027-12-31（管理员快照的 `deepseek_calendar_through`）；之后年份的农历节假日在补充数据之前按高峰日计价，Models 页会在数据到期前 30 天提示。

**预留始终按高峰价。** 空闲价不高于高峰价，所以按高峰价的预留能覆盖任一时段的结算。

**价格核对。** 网关启动 2 分钟后，按导入预览相同的方式读取 DeepSeek 价格页，与所有启用的 DeepSeek 参考价模型核对。只有 DeepSeek 返回 200、正文不超过 1 MiB，且同时包含 `## Model Details` 和 `## Search & Fetch API Pricing` 两个标题时，才算读到价格页；请求失败或缺少任一标题时只记录日志，不改变状态。每次读到价格页都会保存结论并更新 `checked_at`，无论结论是否变化。以下任一情况暂停空闲价（`deepseek_offpeak.suspended:true`）：两个标题之间没有模型表（第一行须是列出 `deepseek-*` 模型的 `MODEL` 表头）；时段说明缺失或与原文不完全一致；任一 `PRICING` 或 `OFF-PEAK` 行或单元格缺失或无法读取；`PRICING` 行重复、不属于三种价格（命中缓存输入、未命中缓存输入、输出）各自的高峰或空闲行，或单元格数不对；空闲价的两倍不等于高峰价；模型的空闲价与价格页不同；参考的模型不在价格页上。暂停期间所有 DeepSeek 请求按高峰价结算，Models 页显示提示，客户看到的模型价格中没有空闲价，只有高峰价。之后的核对一致时恢复空闲价。保存结论后 6 小时再核对；没读到价格页或结论保存失败时，10 分钟后重试，之后每次间隔加倍，最长 6 小时。状态无法读取时按暂停处理。价格页说明文字变化时，导入预览仍给出高峰价，但不给空闲价，并显示 “DeepSeek's off-peak schedule changed; off-peak rates are not applied.”。

**美元与人民币。** 金额字段只用美元。以人民币充值的 DeepSeek 账户按 DeepSeek 的人民币价格扣费，人民币价不是美元价按同一汇率换算（2026-11-30 的两份价表隐含汇率分别约为 6.67 和 6.82），所以该账户的记录成本只是按美元价的估算。控制台对人民币账户给出提示。

**手动定价。** 修改 DeepSeek 模型的任一费率会去掉参考价，同时去掉空闲价：此后客户售价和记录的上游成本都全天按填写的价格计算。如果要加价，成本价应填写你对 DeepSeek 高峰价和空闲价的综合估算。保持费率不变的编辑会保留参考价和空闲价。

## 预留与输出上限

**输出上限。** DeepSeek 模型接受 1 到其 `max_output_tokens` 的输出上限；`max_output_tokens` 最高可设为 `output_limit` 与 393,216 中的较大值，其他模型仍为 65,536。请求没有写上限时，按思考模式补上并按此预留：关闭思考 8,192，effort 为 `max` 或 `ultra` 时 131,072，其余 65,536，都不超过模型的 `max_output_tokens`。关闭思考的写法：Chat 的 `thinking.type` 为 `"disabled"`，或没有 `thinking` 对象时 `reasoning_effort` 为 `"none"`；Responses 的 `reasoning.effort` 为 `"none"`；Messages 的 `thinking.type` 为 `"disabled"`，或没有 `thinking` 对象时 `output_config.effort` 为 `"none"`。

**Messages 的预留。** DeepSeek 说明它可能在模型限制内调高 Claude Code 等客户端请求的 `max_tokens`，所以 Messages 请求原样转发客户端的 `max_tokens`，但只要没有关闭思考，就按 `max_tokens` 与模型输出上限（至少 393,216）中的较大值预留。余额较少的工作空间在 `/anthropic` 上可能因余额不足以预留而收到 402 `budget_unavailable`；关闭思考或改用 `/openai/v1` 可以减少预留。

**输入上界与上下文窗口。** 输入上界为 `2 × (请求体字节数 − 已验证图片的 base64 字节数) + 4096`，每张图片再加 1,025。预留时输入与输出之和不超过上下文窗口（`context_window` 与 1,048,576 中的较大值），先填满单价更高的一侧。按 2026-11-30 的高峰价，`context_window` 为 1,048,576 时示例如下（micro-USD，1 USD = 1,000,000）：

| 请求 | 预留 |
| --- | --- |
| Chat，deepseek-flash，未写上限，61 字节请求体 | 79,909 |
| Chat，deepseek-v4-pro，同上 | 265,091 |
| Chat，deepseek-v4-pro，`reasoning_effort:"max"` | 524,613 |
| Chat，deepseek-flash，`thinking:{type:"disabled"}` | 11,096 |
| Messages，deepseek-v4-pro，`max_tokens` 1,024，未关闭思考 | 1,562,704（关闭思考为 9,623） |
| Messages，deepseek-flash，同上 | 473,125 |
| Messages，deepseek-v4-pro，200 KiB 的 Claude Code 请求 | 2,103,215 |
| Messages，deepseek-v4-pro，2 MiB 请求体 | 2,422,211（flash 为 668,468） |

`context_window` 为空（0）的模型没有这项限制：预留按完整的输入上界加输出上限计算，内容审核的上限值也不受窗口约束，长请求因此预留得多得多，例如上表最后一行变为 7,099,024（flash 为 1,731,380）。导入的 DeepSeek 模型带有 DeepSeek 报告的窗口 1,048,576，手动添加 DeepSeek 模型时也默认填入；只有清空 Models 中的 **Context window** 才会去掉这项限制。应用 DeepSeek 参考价（导入或 **Update reference prices**）时，`context_window` 和 `output_limit` 取模型自身的值与价格页（1,048,576 和 393,216）中的较大值，不会调低，但已清空（0）的窗口会因此恢复为 1,048,576。

结算按实际用量，客户扣款不超过预留，上游成本完整记录；价格超过预留的部分记入 `usage.overrun_micros`（仅管理员可见，正常应为 0，例如 DeepSeek 恢复了客户端省略的推理内容时可能出现）。

## 限额、额度组与错误

DeepSeek 不公布按 Key 的 RPM/TPM 限额，也不返回限流响应头，只按账户限制并发（deepseek-flash 2,500、deepseek-v4-pro 500，由该账户所有 Key 共享）。因此 DeepSeek Key 默认 RPM 10,000、TPM 100,000,000，并发 10：并发默认值按网关内存设定，但只是单把 Key 的上限，不限制网关的总内存。按最坏情况实测（约 2 MiB 的请求体、数 MiB 的流式回复、开启请求记录），每个 DeepSeek 请求占用约 9 MiB 内存，大量请求同时结算时短暂达到 10–15 MiB；网关容器的内存上限为 1Gi、`GOMEMLIMIT` 为 600MiB，三把 Key 各跑满 10 个并发约占 600 MiB。提高某把 Key 的并发或增加 Key 之前，先按此估算网关内存。默认值只用于新建的 Key，已保存的 Key 保留原来的并发设置。DeepSeek Key 默认不设额度组：同一 DeepSeek 账户的 Key 请填写相同的额度组名称，每个账户使用自己的组；额度组的桶取组内最小的限额，多加 Key 不会增加该账户的容量。TPM 在两种格式下都计入输入、缓存读取、缓存写入和输出，准入时加上输出上限。

| 上游返回 | 处理 |
| --- | --- |
| 401、403 | 换下一条路线，该 Key 暂停 5 分钟 |
| 402（余额不足） | 换下一条路线，只暂停该 Key，暂停时间为 5 分钟与 `Retry-After` 中的较大值 |
| 429（账户并发已满） | 换下一条路线，在该 Key 和额度组上暂停该模型，按 `Retry-After`，没有时 5 秒；没有路线时客户端收到 429，`Retry-After` 为 DeepSeek 给出的等待时间（秒），DeepSeek 没有给出有效值时为 5 |
| 5xx | 换下一条路线，本请求不再尝试同一上游的其他 Key；该 Key 暂停 30 秒（有 `Retry-After` 时按其值，最多 5 分钟） |
| 400、404、409、413、415、422 | 保留状态码返回 `upstream_error`，上游成本记为零 |
| 400 且消息包含 `Content Exists Risk` | 见 [内容审核](#内容审核) |

DeepSeek 的错误按 HTTP 状态分类。错误消息中的 `(request_id: …)` 和 `****XXXX` 形式的 Key 后缀会被替换为 `[redacted]`。余额不足时控制台在凭据表中提示，网关不会自动停用 Key。

## 超时与流式

- 每个 DeepSeek 请求最多运行 10 分钟加上每 40 个预留输出 Token 一秒，至少 15 分钟、最多 90 分钟（count_tokens 为 5 分钟）。超时的请求记为 `failed` / `gateway_deadline`：已经向客户端发送过内容的流式请求收到错误事件 “The request exceeded the gateway's time limit.”，尚未发送任何内容的流式请求与非流式请求一样收到 503 `upstream_timeout` 和同一消息。
- 非流式请求：DeepSeek 立即返回响应头、生成完成后才返回正文。响应头须在 90 秒内到达（否则 503 `upstream_timeout`，带 `X-Should-Retry: false`）；等待正文期间，网关每 15 秒空闲写一个 `\n`（JSON 解析器会忽略），直到正文开始。正文被请求时限截断时返回 503 `upstream_timeout` “The request exceeded the gateway's time limit.”（记为 `gateway_deadline`）；正文只有 keep-alive 空白时表示 DeepSeek 没能及时开始处理，返回 503 `upstream_overloaded` “DeepSeek could not start this request in time. Retry later.”，记为 `failed` / `upstream_queue_timeout`。网关已经写出 `\n` 之后，这些错误以 HTTP 200 和同样的 JSON 错误正文返回。长推理请求建议使用流式。
- 流式请求：DeepSeek 的 `: keep-alive` 注释原样转发；上游 3 分钟没有任何数据（包括注释）时记为 `failed` / `upstream_stalled`。已经收到最终用量（Chat 带 `finish_reason` 和 usage 的块，Messages 带 `stop_reason` 的 `message_delta`）但没有收到 `[DONE]` 或 `message_stop` 的流按完成结算，网关补发结束标记。`/anthropic` 上 DeepSeek 排队超时的无名错误帧改写为 `event: error`（`overloaded_error`），尚未向客户端发送任何内容时返回 503 `upstream_overloaded`。只有 DeepSeek 文档中的排队超时形态记为 `failed` / `upstream_queue_timeout`：任何格式下第一个数据事件是没有 `event:` 行的 `data: {"error":…}` 帧的流；没有任何数据事件就结束的流（通常只收到 `: keep-alive` 注释）；以及正文只有空白的非流式回复（见上一条）。没有数据事件的流结束时，已转发过注释的客户端收到错误事件 “The upstream stream ended before completion”，尚未收到任何内容的客户端收到 503 `upstream_error`；先触发 3 分钟停滞或请求时限的仍分别记为 `upstream_stalled`、`gateway_deadline`。其他没有用量的错误事件，包括第一个事件，都记为 `upstream_stream_error`。超过 1 MiB 的 Responses 事件分段原样转发，网关只读取其中的类型、状态、错误和用量。
- 发布时，运行时间超过发布宽限期的 DeepSeek 请求会被中断；网关停止前最多等待 5 秒让它们完成结算并释放并发，没有用量的请求按下文的上限规则核对成本。

## 图片

`deepseek-flash` 接受图片（与其他模型相同的图片格式和限制，建议使用 base64 data URL），每张图预留 1,025 Token。`deepseek-v4-pro` 只读取文本：发给它的图片照常校验并计入预留，然后在转发时替换为文本 `[Unsupported Image]`（Chat 为 `{"type":"text"}`，Responses 为 `{"type":"input_text"}`，包括 `function_call_output` 和 `custom_tool_call_output` 内；Messages 和 count_tokens 为 `{"type":"text"}`，包括 `tool_result` 内；图片的 `cache_control` 保留在替换后的文本上），替换数量记录在请求用量的 `images_removed` 中，客户可在请求详情中看到。模型的 **Accepts images**（`input_modalities`）决定是否替换；DeepSeek 模型未设置时视为只读文本。

## Responses：无状态续接

DeepSeek 的 Responses API 不保存回复。RelayPine 不为 DeepSeek 回复建立绑定，`GET` 和 `DELETE /openai/v1/responses/{id}` 直接返回 404 `not_found`，不调用上游。多轮对话由客户端把之前的输出项（包括 `reasoning` 项，其 `content` 为 `reasoning_text`）放回 `input`；`input` 中的 `encrypted_content`，无论位于哪一项，都在转发前去掉（工具调用的 `arguments` 和 `input`、`cache_control` 以及工具定义内的原样转发），DeepSeek 本身也不使用它。请求详情会把 reasoning 项显示为思考内容。

## Anthropic 格式

- `?beta=true` 只在 `POST /anthropic/v1/messages` 和 `/anthropic/v1/messages/count_tokens` 上接受，不转发；其他查询参数仍返回 400。
- DeepSeek 模型接受任何格式正确的 `anthropic-beta` 并丢弃；空项、超长列表和 `server-side-fallback-*` 仍返回 400。
- `context_management` 被接受并在转发前去掉，count_tokens 还会去掉 `metadata`；`cache_control.ttl:"1h"`、`tool_reference`、`tool_addition` 被接受。
- 请求头只发送 `Content-Type`、`Accept`、`Authorization: Bearer` 和 `Anthropic-Version`（客户端的值或 `2023-06-01`），从不发送 `Anthropic-Beta` 或 `Anthropic-Workspace-Id`。
- count_tokens 不预留、不向客户收费，上游成本记为零（若确认 DeepSeek 对其计费，改为按输入价记录成本）。

## 租户隔离

DeepSeek 按终端用户 ID 隔离提示缓存。网关在每个 DeepSeek 请求（count_tokens 除外）中写入自己的用户 ID：Chat 的 `user_id`（并去掉 `user` 和 `safety_identifier`）、Responses 的 `user`（并去掉 `safety_identifier` 和顶层的 `user_id`）、Messages 的 `metadata.user_id`（保留其他 `metadata` 字段，去掉顶层的 `user_id`）。该 ID 为 `rp_` 加上由 `MASTER_KEY` 派生的密钥对租户、项目和客户端自己的用户字段计算的 HMAC-SHA256 前 40 位十六进制；客户端自己的用户字段取以下字段中第一个非空字符串：Chat 的 `user_id`、`safety_identifier`、`user`，Responses 的 `user`、`safety_identifier`、`user_id`，Messages 的 `metadata.user_id`、`user_id`。DeepSeek 看不到客户端原始值，请求详情保留客户端原始请求体。2026-11-30 的实测确认：相同 ID 命中缓存，不同 ID 或不带 ID 都不命中，所以不同租户不会共享缓存的提示前缀。网关缺少该密钥时（它在启动时由 `MASTER_KEY` 派生）不发送请求：DeepSeek 模型的请求通过校验后、预留前返回 503 `configuration_unavailable` “DeepSeek tenant isolation is not configured.”；其他厂商模型在指向 `api.deepseek.com` 的旧上游上的这次尝试不发送，改走下一条路线，没有路线时返回同样的 503。count_tokens 不需要该密钥。

## 在编程 Agent 中使用

开启图片输入的 `deepseek-flash` 在 Messages、`count_tokens`、Chat Completions 和 Responses 中每次请求最多可含 600 张图，历史消息和工具返回的图片一并计数。超过 20 张仅走 DeepSeek 官方。按[官方图像规范](https://api-docs.deepseek.com/zh-cn/guides/vision/)，15 张及以上的图片每边最多 4096 像素。网关普通请求上限为 2 MiB，Flash 的 Anthropic 图片请求总上限为 8 MiB，单图 base64 与非图片部分各限 2 MiB，单图最多 1600 万像素，合计最多 3200 万像素。各项限制和模型上下文限制同时生效。超过限制时请在客户端压缩历史截图。请把自动压缩阈值设在 30 万 Token 以下，不要使用 `[1m]` 模型后缀。以下示例中的模型 ID 是常见的导入结果，请替换为后台实际发布的 ID；`https://relaypine.com` 换成你的部署地址。

**Claude Code：**

```sh
export ANTHROPIC_BASE_URL=https://relaypine.com/anthropic
export ANTHROPIC_AUTH_TOKEN=<RelayPine API key>
export ANTHROPIC_MODEL=deepseek-flash
export ANTHROPIC_DEFAULT_OPUS_MODEL=deepseek-flash
export ANTHROPIC_DEFAULT_SONNET_MODEL=deepseek-flash
export ANTHROPIC_DEFAULT_HAIKU_MODEL=deepseek-flash
export CLAUDE_CODE_SUBAGENT_MODEL=deepseek-flash
export CLAUDE_CODE_AUTO_COMPACT_WINDOW=300000
# 可选：主模型改用 deepseek-v4-pro。
# deepseek-v4-pro 只读取文本：图片会以 [Unsupported Image] 送达。
# export ANTHROPIC_MODEL=deepseek-v4-pro
```

Claude Code 不知道哪个模型只读取文本，粘贴的截图会发给当前模型，所以默认全部使用支持图片的 `deepseek-flash`，包括后台任务使用的小模型（`ANTHROPIC_DEFAULT_HAIKU_MODEL`）。需要 `deepseek-v4-pro` 时取消最后一行的注释：它只读取文本，图片以 `[Unsupported Image]` 送达；`/model` 中的 opus、sonnet 和 haiku 仍指向 `deepseek-flash`。

通过 RelayPine 无法使用 DeepSeek 的联网搜索，请在 `~/.claude/settings.json` 或项目的 `.claude/settings.json` 中禁用 WebSearch 工具：

```json
{
  "permissions": {
    "deny": ["WebSearch"]
  }
}
```

**Codex**（`~/.codex/config.toml`，`RELAYPINE_API_KEY` 为 RelayPine 访问 Key）：

```toml
model = "deepseek-v4-pro"
model_provider = "relaypine"
model_context_window = 300000
model_auto_compact_token_limit = 250000
model_catalog_json = "~/.codex/relaypine-models.json"
web_search = "disabled"

[model_providers.relaypine]
name = "RelayPine"
base_url = "https://relaypine.com/openai/v1"
wire_api = "responses"
env_key = "RELAYPINE_API_KEY"
```

`web_search` 这一行可以省略：Codex 默认的 `cached` 模式发送 `external_web_access:false` 的搜索工具，网关在转发前移除它（计入 `tools_removed`）；只有实时联网搜索被拒绝（消息见上文的拒绝列表）。Codex 在 `--yolo` 或其他完全访问沙箱下默认使用实时搜索（`live`），这类运行请保留 `web_search = "disabled"` 或改为 `"cached"`。不要启用 DeepSeek 一键脚本写入的 `standalone_web_search` 和 `supports_standalone_web_search`：它们调用的是 DeepSeek 单独计费的搜索接口，RelayPine 不提供。

模型目录 `relaypine-models.json` 让 Codex 知道模型的上下文窗口、思考等级和输入类型。以 DeepSeek Codex 接入文档中的 `models.json`（与其一键脚本写入的 `~/.codex/models.json` 相同）为基础，把两个模型的 `context_window` 和 `max_context_window` 改为 300000，并保持 `deepseek-v4-pro` 的 `input_modalities` 为 `["text"]`。已运行过 DeepSeek 脚本时可以直接转换：

```sh
jq '.models |= map(select(.slug == "deepseek-flash" or .slug == "deepseek-v4-pro")
  | .context_window = 300000 | .max_context_window = 300000)' \
  ~/.codex/models.json > ~/.codex/relaypine-models.json
```

两个模型条目中需要确认的字段如下（其余字段保持 DeepSeek 文件中的值）：

```json
{
  "models": [
    { "slug": "deepseek-flash", "input_modalities": ["text", "image"],
      "context_window": 300000, "max_context_window": 300000,
      "apply_patch_tool_type": "freeform", "default_reasoning_level": "high" },
    { "slug": "deepseek-v4-pro", "input_modalities": ["text"],
      "context_window": 300000, "max_context_window": 300000,
      "apply_patch_tool_type": "freeform", "default_reasoning_level": "high" }
  ]
}
```

DeepSeek 的模型目录带有 `multi_agent_version`（v2），Codex 因此会把多 Agent 协作工具作为 `namespace` 工具发送。网关接受内部全是函数工具的 `namespace` 并原样转发，所以目录的其余字段保持原样即可，不需要删除或清空 `multi_agent_version`。

不使用模型目录时 Codex 使用默认元数据：上下文窗口按 272,000 计算，没有思考等级选择。

## 旧模型名与别名

`deepseek-chat` 和 `deepseek-reasoner` 是 DeepSeek 已宣布停用的旧名称，不在价格页和模型列表中，不能导入。需要兼容旧客户端时，可以在 **Models & rates → Add model** 中手动添加别名：

| 模型 ID | 提供商 | 上游模型 ID | Thinking off by default |
| --- | --- | --- | --- |
| `deepseek-chat` | DeepSeek | `deepseek-flash` | 打开（`default_thinking:"disabled"`） |
| `deepseek-reasoner` | DeepSeek | `deepseek-flash` | 关闭 |

`default_thinking:"disabled"` 让没有指定推理模式的请求关闭思考（Chat 和 Messages 加上 `thinking:{type:"disabled"}`，Responses 加上 `reasoning:{effort:"none"}`），与原 `deepseek-chat` 一致：默认输出上限 8,192，Messages 不按输出上限预留；客户端仍可以显式开启思考。别名的上游是 `deepseek-flash`，保存后在 **Update reference prices** 中选中并应用，即按 deepseek-flash 的参考价（含空闲价）计费；手动定价则全天按填写的价格计费。

## 内容审核

DeepSeek 内容审核拒绝输入时返回 400，消息包含 `Content Exists Risk`，DeepSeek 按命中缓存价对被拒绝的输入计费。网关把这类请求记为 `failed` / `upstream_400`，用量为零，`usage.cost_basis` 为 `content_review_bound`：上游成本按输入上界（不超过上下文窗口）乘以该时段的命中缓存成本价记录，客户按同一上界乘以命中缓存售价扣费（不超过预留），账本说明为 “DeepSeek content review refused the input; DeepSeek bills refused input at the cache-hit price.”。网关按工作空间统计内容审核拒绝（旧上游上的也计入），计数窗口从第一次拒绝起算 10 分钟；窗口内超过 20 次后，直到窗口结束，该工作空间的 DeepSeek 模型请求在通过校验后、预留前返回 429 `content_review_limited`，消息为 “DeepSeek's content review refused more than 20 of this workspace's requests in 10 minutes, so DeepSeek models are paused for this workspace. Retry in <n> seconds.”，`Retry-After` 为窗口剩余秒数。计数无法读写时不暂停。

## 没有用量时的成本

请求没有拿到 DeepSeek 的用量时（客户端先断开，或 `upstream_timeout`、`upstream_transport`、`invalid_response`、`upstream_stream_incomplete`、`upstream_queue_timeout`、`upstream_stalled`、`gateway_deadline`；回复完成但用量无法读取的请求状态记为 `usage_unavailable`），客户预留立即释放、不扣费（账本说明 “No verifiable DeepSeek usage; no customer charge”），上游成本预留保留，请求显示为 `cost_status:"pending"`。24 小时后对账任务把上游预留记为成本；整个请求都在空闲时段且空闲价未暂停时记一半。这类记录带 `usage.cost_basis:"reservation_bound"`，`cost_status` 为 `bounded`，请求详情标为上限值。网关在结算前停止的请求同样处理。DeepSeek 对客户端中途取消的请求可能只按已生成部分计费，因此这类上限值通常高于实际账单。

## 合规

- 官方通道的请求由 DeepSeek 在中华人民共和国境内按其条款与隐私政策处理，适用中国法律。控制台的模型页、请求详情和接入说明都向客户说明这一点。
- DeepSeek 开放平台服务条款把开发者视为面向终端用户的服务提供者：需要向终端用户提供隐私说明（第 3.3 条），并告知输出由 AI 生成（第 8.1 条）。运营者应在自己的客户条款中把这些义务转达给客户，以 DeepSeek 条款原文为准。
- 页面中的 DeepSeek 名称只用于标识支持的 API 和上游服务，不代表合作关系（第 5.3 条）。
- 网关不启用 DeepSeek 的 `safety_check`：启用后 DeepSeek 按推理步骤限制输出，单个请求的成本无法设定上限。客户端只能省略它或发送 `{"level":"low"}`。面向公众提供服务时，内容安全和 AI 标识由运营者自行处理。

## 运维

**状态报告**（只读，不输出秘密）：

```sh
kubectl -n relaypine-dev exec <gateway pod> -- /gateway deepseek status
```

输出 JSON：DeepSeek 上游和指向 `api.deepseek.com` 的旧上游、DeepSeek 模型、风险计数（启用的旧上游、允许所有模型的 Anthropic 兼容上游、手动定价的 Claude 模型、使用其他厂商名称的 DeepSeek 模型、`deepseek-official` 被其他记录占用）、成本、空闲价核对状态及节假日数据截止日期。只需要 `MYSQL_DSN`。

成本 `costs` 中，以下三项都是 `{count,micros}`（请求数与金额）：

- `in_flight_over_1h`：客户预留仍在、阶段为 `reserved` 或 `pending_usage`、发起已超过 1 小时的请求，即仍在运行的长请求（DeepSeek 请求最长 90 分钟）。
- `awaiting_bound`：阶段为 `cost_bounding`、发起尚未超过 24 小时加一次对账的请求，即没有用量、等待对账任务按上限值记录成本的请求，属于正常状态。
- `stuck`：阶段为 `cost_bounding`、发起已超过 24 小时加一次对账，或阶段为 `cost_pending`（只有回滚后的旧版网关会留下）、发起已超过 24 小时加一次对账再加 1 小时（这类请求每小时才转入一次 `cost_bounding`），仍未记录成本的请求。它应始终为 0，非零即告警，需要检查对账任务的日志。

另有 14 天内按上限值记录的成本，以及价格超出预留的次数。

**停用开关**（默认只预览，加 `--apply` 才修改；只改 `enabled` 字段）：

```sh
kubectl -n relaypine-dev exec <gateway pod> -- /gateway deepseek disable            # 预览
kubectl -n relaypine-dev exec <gateway pod> -- /gateway deepseek disable --apply    # 停用 DeepSeek 上游及其 Key
kubectl -n relaypine-dev exec <gateway pod> -- /gateway deepseek disable --apply --include-legacy
kubectl -n relaypine-dev exec <gateway pod> -- /gateway deepseek enable --ids deepseek-official,<credential id> --apply
```

`disable` 停用所有启用的 DeepSeek 上游及其 Key，加 `--include-legacy` 时也停用指向 `api.deepseek.com` 的旧上游及其 Key。之后新的 DeepSeek 请求返回 503 “No eligible upstream for this model”，DeepSeek 模型从 `/v1/models` 中消失。`enable` 只重新启用列出的上游或 Key（必须属于 DeepSeek 路线，旧上游也可以）。输出 JSON `{version,action,mode,changed:[{id,kind,provider,legacy}]}`（`mode` 为 `dry_run` 或 `apply`，`kind` 为 `endpoint` 或 `credential`）；出错时输出 `{"error":…}` 并以 1 退出，参数用法错误时以 2 退出。执行 `disable --apply` 时保存它输出的 JSON：恢复时把 `changed` 中的每个 ID（上游和 Key）都传给 `enable --ids`，只重新启用上游不会恢复它的 Key。发布过程中不要用 `deploy/relaypine-gateway` 选择 Pod，按镜像标签 `sha-<发布提交>` 选择运行新版本的 Pod。

**核对 SQL**（只读；`created_at`、`updated_at` 存的是 UTC 时间，`NOW()` 随会话时区变化，与当前时间比较用 `UTC_TIMESTAMP(6)`）：

```sql
-- 对账任务本应已记录成本却仍未记录的 DeepSeek 请求（与 status 的 costs.stuck 相同，应为 0）
-- 55 秒为一次对账（运行间隔加单次时限）；cost_pending 每小时才转入一次 cost_bounding，所以再加 1 小时
SELECT COUNT(*) AS n, COALESCE(SUM(cost_reserved_micros),0) AS held
FROM requests
WHERE JSON_UNQUOTE(JSON_EXTRACT(price_snapshot,'$.provider')) = 'deepseek'
  AND ((phase = 'cost_bounding' AND created_at < UTC_TIMESTAMP(6) - INTERVAL 24 HOUR - INTERVAL 55 SECOND)
    OR (phase = 'cost_pending' AND created_at < UTC_TIMESTAMP(6) - INTERVAL 25 HOUR - INTERVAL 55 SECOND));

-- 所有仍持有上游成本预留的 DeepSeek 请求（运行中、等待按上限记账与卡住的都算），用于与 DeepSeek 余额对账
SELECT COUNT(*) AS n, COALESCE(SUM(cost_reserved_micros),0) AS held
FROM requests
WHERE cost_hold_active = TRUE
  AND JSON_UNQUOTE(JSON_EXTRACT(price_snapshot,'$.provider')) = 'deepseek';

-- 最近 14 天每天（UTC 日期）按上限值记录的成本，各行合计与 status 的 costs.bounded_14d 相同（最早一天只算窗口内的部分）：
-- reservation_bound 为没有用量的请求（客户端断开、超时、排队超时、中断或网关停止等，见“没有用量时的成本”），content_review_bound 为内容审核拒绝
SELECT DATE(created_at) AS d, JSON_UNQUOTE(JSON_EXTRACT(usage_json,'$.cost_basis')) AS basis,
       COUNT(*) AS n, SUM(cost_micros) AS booked
FROM requests
WHERE JSON_UNQUOTE(JSON_EXTRACT(usage_json,'$.cost_basis')) IN ('reservation_bound','content_review_bound')
  AND created_at >= UTC_TIMESTAMP(6) - INTERVAL 14 DAY
GROUP BY d, basis ORDER BY d DESC, basis;

-- 价格超出预留的请求（正常应为 0）
SELECT id, model, provider, created_at, JSON_EXTRACT(usage_json,'$.overrun_micros') AS overrun
FROM requests
WHERE CAST(JSON_EXTRACT(usage_json,'$.overrun_micros') AS SIGNED) > 0
ORDER BY created_at DESC LIMIT 50;

-- 某个 DeepSeek Key 在 [t1, t2)（UTC）内按时段汇总的成本，与 DeepSeek 余额变化对比（再加上第二条“仍持有的上游成本预留”）
SELECT JSON_UNQUOTE(JSON_EXTRACT(usage_json,'$.price_period')) AS period,
       COUNT(*) AS n, SUM(cost_micros) AS cost
FROM requests
WHERE credential_id = ? AND updated_at >= ? AND updated_at < ? AND cost_hold_active = FALSE
GROUP BY period;
```

发布、回滚、节假日数据和价格更新的步骤见 [运维说明](operations.md#deepseek-官方-api)。

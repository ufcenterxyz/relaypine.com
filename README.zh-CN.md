# RelayPine

[English](README.md) · 简体中文 · [官网](https://relaypine.com) · [GitHub](https://github.com/ufcenterxyz/relaypine.com)

开源、自部署的 Claude / OpenAI / DeepSeek API 中转平台：原生协议、多上游与多 Key 调度、独立 SOCKS5 出口，以及用量和预算管理。DeepSeek 官方 API 用一把 Key 同时提供 OpenAI 与 Anthropic 两种格式，DeepSeek 模型在两个 base URL 上使用同一个模型 ID，按 DeepSeek 的高峰与空闲时段计价。

用户在 [relaypine.com](https://relaypine.com) 使用邮箱验证码登录，获得独立工作区、API Key 和初始为零的钱包。管理入口为 [admin.relaypine.com](https://admin.relaypine.com)，同样使用邮箱验证码，仅允许 `SUPERADMIN_EMAIL` 指定的管理员访问。Stripe 充值、退款、支付回调与支付任务已移除；管理员通过带理由的额度调整为工作区记入余额。

## 线上发布

仓库中的 `k8s/` 和发布工作流用于维护者的 relaypine.com 部署。自部署需替换域名、命名空间、镜像仓库、管理员邮箱及反向代理地址，并配置自己的秘密；fork 默认不会运行维护者的发布任务。

GitHub Actions 在推送 `dev-tag/v*` 标签时运行检查，构建 Web 和 Gateway 镜像，部署至新加坡 TKE 的 `relaypine-dev` 命名空间。该环境运行生产配置，使用独立 MySQL 数据库和持久化 Redis；不要将命名空间中的数据视为可随时丢弃的测试数据。

邮箱登录入口为 [relaypine.com/?auth=login](https://relaypine.com/?auth=login)。在线 API 的 base URL 分别为 `https://relaypine.com/openai/v1` 和 `https://relaypine.com/anthropic`。部署、TLS、密钥备份与回滚约束见 [k8s/README.md](k8s/README.md)。

## 本地启动

需要 Go 1.26、Node.js 22.23.4（在仓库根目录运行 `nvm install && nvm use`）、Yarn 1、Docker Compose。

```sh
SUPERADMIN_EMAIL=you@example.com make setup
# 在 .env 配置 MAILGUN_API_KEY、MAILGUN_DOMAIN、MAILGUN_FROM
make infra
make gateway  # 终端一
make console  # 终端二
```

- 用户控制台：[localhost:4810](http://localhost:4810)；管理控制台：[admin.localhost:4810](http://admin.localhost:4810)。
- 网关：`http://127.0.0.1:4811`，提供 `/healthz`、`/readyz`。
- 登录使用邮箱收到的 6 位验证码，不需要密码。普通邮箱验证后创建客户账号；管理域名只允许已验证的配置管理员。
- 配置 `.env` 中的 `MAILGUN_API_KEY`、`MAILGUN_DOMAIN`、`MAILGUN_FROM`，使用已验证的发信域名。`MAILGUN_API_BASE` 默认为美国区域，欧盟区域使用 `https://api.eu.mailgun.net`。未配置时发送接口返回邮件不可用，不会在页面或日志中显示验证码。
- 初始化脚本生成数据库和加密凭据，并保存你提供的管理员邮箱。缺少或无效的 `SUPERADMIN_EMAIL` 会阻止网关启动；`BOOTSTRAP_EMAIL` 与 `BOOTSTRAP_PASSWORD` 不再使用。已有安装可执行 `SUPERADMIN_EMAIL=you@example.com make setup`，只补齐缺失配置，不覆盖现有秘密。
- `.env`、上游 Key、代理凭据和 `MASTER_KEY` 禁止提交到 Git。`MASTER_KEY` 用于加密上游秘密，必须独立备份。

## 登录与权限

官网统一使用邮箱验证码登录。验证邮箱后按事务创建或恢复该用户的工作区、默认项目和钱包，不自动发放余额。历史候补记录本身不能用于登录或授予权限，必须重新完成邮箱验证。

主站和管理站的 Cookie、验证码和会话作用域分开。服务端按实际 Host 和对应 Origin 验证请求；主站不提供管理 API 或采购成本，即使管理员登录主站，也只获取自己的客户视图。普通用户只能读取和操作自己工作区的资源。旧密码登录入口仍已停用。

管理员身份需同时满足配置的邮箱和服务端管理标记，并通过一次性验证码验证。旧密码会话失效；原有同邮箱普通账号提升时撤销旧会话与访问 Key。验证码有效期为 10 分钟，60 秒后可重发，最多尝试 5 次，成功后立即消费；Redis 只存带密钥的摘要，不保存明文验证码。

## 首次配置

1. **Upstreams**：默认官方 OpenAI / Anthropic host 和自动创建的 **DeepSeek official**（地址固定，两种格式共用一把 Key），也可添加兼容 host；支持是否带 `/v1`。指向 `api.deepseek.com` 的 OpenAI / Anthropic 兼容 host 不能再保存为启用，请改用 DeepSeek official。已保存 host 的提供商不能修改。
2. **Egress proxies**：按需添加 `socks5://user:password@host:port`，每把上游 Key 可绑定固定出口。代理不可用不会自动直连。
3. **Credentials**：选择平台/上游并粘贴 API Key，点击验证即可读取可用模型和有权限获取的工作区、限额，再保存。名称、共享额度组和容量都有默认值；出口代理、预算及手动覆盖位于高级设置。Anthropic 未绑定工作区的 identity key 可自动发现工作区；存在多个工作区时需要选择一个。DeepSeek Key 验证时还会读取账户余额；它默认 RPM 10,000、TPM 100,000,000、并发 10（按网关内存设定的单 Key 上限，并不限制网关总内存：增加 Key 或调高并发前，请按每个并发 DeepSeek 请求 10–15 MiB 预算网关内存，见 [部署说明](k8s/README.md#gateway-memory)）、不设额度组，同一 DeepSeek 账户的 Key 请填写同一个额度组。
4. **Models & rates**：通过 **Import from upstream** 多选模型并预览参考价，协议、ID、名称和输出上限自动填入。匹配官方标准价格（包括长 prompt 的加价、OpenAI 的 Flex 价格和 DeepSeek 的空闲时段价格）时，售价和参考成本默认 1:1；未知型号及第三方 host 需明确配置价格后启用。已有模型跳过，不覆盖原配置。使用 **Update reference prices** 预览并更新既有模型的最新参考价。
5. **Routing**：选择最低负载、最高剩余预算或均衡策略，先过滤权限、容量、预算和出口不满足条件的 Key。
6. **备用通道（可选）**：在 Upstreams 添加 OpenRouter 或 ZenMux 的 Key。**Check key** 不发起付费推理即可确认 Key，并列出该服务商按官方模型名提供了哪些已启用模型。只有某个模型的所有官方通道都出错、Key 被拒绝、被限流或预算用完时才会使用备用通道，并按设置的顺序尝试。OpenRouter 直接用该 API Key 显示账户余额；ZenMux 需要填写可选的 Management API Key 才能显示余额。设置了额度上限的 OpenRouter Key 还会显示该 Key 剩余的额度。
7. 管理员为目标客户工作区记入带理由的额度调整。该客户创建访问 Key 后使用原生 SDK 调用；请求预留并扣减 RelayPine 余额，余额不足时不会发送到上游。

预算是**本网关记录的本地上限**，不代表供应商实时余额。上游预算为 `0` 表示不设置本地总成本上限；它仍受速率和并发限制。平台只读取 DeepSeek 账户和 OpenRouter / ZenMux 备用通道的余额用于显示，余额不参与预算、选路或停用。

### 上游密钥的费用来源

主通道只填写供应商签发的 API 密钥。请勿导入个人登录令牌、Cookie 或账号导出文件。在「上游服务 → 密钥与地址」中，将「API 费用来源」设为「按量付费」或「订阅 / 额度包」。尚未分类的旧密钥显示为「未标记」。

打开「上游服务 → 用量」可按凭据查看最近 30 天的成功请求、已知 Token、换路次数和网关记录的成本。统计直接读取已有请求，不需要导入历史数据。更换密钥会沿用原凭据的历史。未报告的用量、未确定的成本和已记录的成本上界单独显示。

同一组织可能先使用订阅赠送的额度，再使用已购买的额度。模型列表、限流和网关记录都不能确定每次请求从哪份余额扣除。请以供应商组织账单为准。没有明确依据时，保留「未标记」。

在「订阅与额度包」中为每份月包或额度包建一条记录。共用同一份额度的密钥关联到同一套餐。填写续费或到期日期，并按供应商后台的数据手动更新余量。余量留空表示未知，填 0 表示用完。网关监控会提示未来 7 天内需续费或到期、已过日期、余量为零的套餐。归档可停止提醒，并保留密钥关联。

请向供应商核实重置周期和超额费用。套餐记录不影响路由、限流、模型定价、本地预算或结算。密钥本地预算为 0 表示不限额。已绑定密钥的地址允许修改路径，更换协议、主机或端口时需要新建地址并重新填写密钥。

## API 入口

| 协议 | 本地 base URL | 支持接口 |
| --- | --- | --- |
| OpenAI | `http://127.0.0.1:4811/openai/v1` | Chat Completions、Responses 创建/查询/删除、Images 生成与编辑、Models |
| Anthropic | `http://127.0.0.1:4811/anthropic` | Messages、Count tokens、Models |

使用 `Authorization: Bearer rp_live_...` 或 Anthropic 的 `x-api-key`。上游秘密只存于服务端。访问 Key 不存在、已撤销或已停用时返回 401；网关无法查询访问 Key（例如数据库不可用）时返回 503 `service_unavailable` 并带 `Retry-After: 5`，客户端应稍后重试，而不是当作 Key 无效。Chat Completions、Responses、Messages、Count tokens 和两个 Models 接口也可以不带 `/v1`（如 `/openai/chat/completions`、`/anthropic/messages`），按对应的 `/v1` 路径处理；Images 接口仍须使用 `/openai/v1`。DeepSeek 模型同时出现在两个 base URL 下。保留 JSON / SSE 原生字段，不做 Claude 与 OpenAI 跨协议转换。支持文本及客户端执行的函数工具，Responses 还接受 Codex 多 Agent 工具使用的 `namespace` 工具（其中须全是函数工具）；Anthropic Messages 和 Count tokens 还支持 user content 中的内联 base64 PNG/JPEG，包括 user 消息内的 `tool_result.content`。Chat Completions 与 Responses 支持 user content 中的 OpenAI 图片输入（Responses 还支持函数与自定义工具输出中的图片），可用 https URL 或 base64 的 PNG、JPEG、WebP、GIF data URL，不接受文件 ID。每张图片先按该模型在对应 `detail` 下的最高 Token 预留（例如 gpt-5.4 的 `high` 为 3,001；GPT-6 Astra 的 `auto`，以及 OpenAI 未公布规则的模型，为 36,001），再按 OpenAI 报告的输入 Token 结算。发送较多图片时使用 `detail: "high"` 或 `"low"` 可减少预留。文件输入及引用、音频、除 Responses 图像生成和联网搜索以外的托管工具及后台生成仍不支持。Responses 可以使用 `image_generation` 工具：图像模型（默认 `gpt-image-2`）按自己的价格计费，加在文本模型的 Token 之上，用量取自 OpenAI 的 `tool_usage`；由于 OpenAI 可能漏报或少报，每张生成的图像至少按 OpenAI 计算器对其尺寸和质量的值计费，没有报告时按最坏情况计费。`max_tool_calls`（默认 1，最多 4）限制每个回复的图像数量。Responses 还可以使用 `web_search` 或 `web_search_preview` 工具（例如 `tools: [{"type": "web_search", "user_location": {"type": "approximate", "country": "US"}}]`，加上 `include: ["web_search_call.action.sources"]` 可拿到模型查阅过的全部来源）：每次搜索按 OpenAI 的单次价格计费（每千次 $10；`web_search_preview` 搭配非推理模型为每千次 $25），模型读取的网页内容计入它的输入 Token。`max_tool_calls`（默认 10，最多 20）限制每个回复的调用次数，每次允许的调用在结算前预留完整的 128,000 Token 上下文输入，调低它可以少占余额。请求用量里的 `web_search_calls` 和 `web_search_micros` 是搜索次数和费用。Chat Completions 的 `web_search_options` 暂不支持。图像生成通过 OpenAI Images API（`/openai/v1/images/generations`、`/openai/v1/images/edits`）使用 GPT Image 2 或 2.5 模型，按 OpenAI 返回的用量计费：文本输入、输入图像和生成图像的 Token 分别按公布价格计价；每个请求先按尺寸、质量和张数预留最坏情况，再按实际金额结算。编辑接口接受上传的 PNG、JPEG、WebP 图片和 base64 data URL，不接受文件 ID 或远程 URL。Responses 续接按租户和项目校验并固定原上游凭据。只有上游在产生任何输出之前明确拒绝（请求没有发出，或返回 HTTP 401、402、403、429、5xx），请求才会换到下一条通道；每个请求最多尝试三条通道，官方通道优先。结果未知的请求（例如请求发出后连接中断）不会重放。Responses 和 Token 计数不会使用备用通道，因为其他服务商无法接续它们保存的状态。非流式请求须在 90 秒内拿到上游回复，否则以 503 `upstream_timeout` 失败。非流式回复要等全部生成完才开始返回，所以可能耗时更久的请求（例如高质量图像或长时间推理）请使用流式。流式请求最多可等待上游五分钟（Flex 请求 15 分钟）：上游没有数据时，网关每 15 秒发送一个 SSE 注释（`: keepalive`），必要时由网关先开始流；之后发生的错误以 SSE error 事件返回。

Responses 和 Chat Completions 支持 `service_tier: "flex"`，即 [OpenAI 的 Flex 处理](https://developers.openai.com/api/docs/guides/flex-processing)：处理更慢，按 OpenAI 的 Flex 价格计费，例如 gpt-6.1-terra 每百万 Token 输入 $0.50、缓存输入 $0.025、输出 $2.50，是标准价的一半。只有官方参考价中带 Flex 价格的模型接受 Flex，也只走官方 OpenAI 通道，不会走备用通道。Flex 请求按 Flex 价预留，按 OpenAI 报告的实际处理等级结算：Flex 按 Flex 价，若 OpenAI 实际按 default 等级处理则按标准价。联网搜索的单次价格不变。OpenAI 的 Flex 容量不足时，客户端收到 429 `flex_unavailable`（type 为 `resource_unavailable`），带 OpenAI 给出的 `Retry-After`；不收费，同一把 Key 照常处理其他请求。可稍后退避重试，或去掉 `service_tier: "flex"` 按标准价重发。Flex 请求请用流式：流式最长可运行 15 分钟，非流式仍须在 90 秒内拿到回复。

生成图像使用 OpenAI Images API 和 GPT Image 2 或 2.5 模型（`gpt-image-2`、`gpt-image-2.5-sunburst`、`gpt-image-2.5-flare`）：

```ts
import OpenAI from "openai";

const client = new OpenAI({ baseURL: "https://relaypine.com/openai/v1", apiKey: process.env.RELAYPINE_API_KEY });
const result = await client.images.generate({
  model: "gpt-image-2",
  prompt: "A lighthouse at dusk, watercolor",
  size: "1024x1024",
  quality: "medium",
});
const png = Buffer.from(result.data![0].b64_json!, "base64");
```

已配置且支持视觉的模型可使用原生 SDK：

```ts
import Anthropic from "@anthropic-ai/sdk";
import { readFile } from "node:fs/promises";

const client = new Anthropic({
  apiKey: process.env.RELAYPINE_API_KEY,
  baseURL: "https://relaypine.com/anthropic",
});
await client.messages.create({
  model: "your-enabled-vision-model", // 替换为已启用且授权的模型别名
  max_tokens: 256,
  messages: [{ role: "user", content: [
    { type: "image", source: {
      type: "base64", media_type: "image/png",
      data: (await readFile("screenshot.png")).toString("base64"),
    } },
    { type: "text", text: "描述这张图片。" },
  ] }],
});
```

每次请求默认最多 20 张图，包含 base64、文本和 JSON 共 **2 MiB**。启用图片输入的 deepseek-flash 最多 600 张图，超过 20 张仅走 DeepSeek 官方。Flash 的 Anthropic 图片请求最多 8 MiB，单图 base64 和非图片部分各限 2 MiB。网关解码限制为每轴最多 8,000 像素、单图最多 1,600 万像素、总计最多 3,200 万像素；只接受完整静态 PNG/JPEG，声明类型必须与文件一致。建议编码前裁剪或缩小尺寸；照片可用 JPEG 压缩，文字和图表通常适合 PNG。base64 比二进制约增加三分之一体积，还需为 JSON 和文本留出空间。网关不缩放或重新压缩图片，图片 payload 原样转发。图片数据不写入运行日志，只随请求正文加密保存，供请求详情查看。

控制台的请求详情展示客户端发出的请求正文和客户端收到的响应，并按对话、工具调用、流式输出和内联图片格式化显示。正文加密存储，默认长期保留；`REQUEST_BODY_RETENTION_DAYS` 可设置保留天数，`REQUEST_BODY_CAPTURE=false` 停止记录。正文存于 MySQL；设置 `OBJECT_STORAGE_*` 后改存 S3 兼容对象存储（COS、S3、R2、MinIO），旧正文由存储桶生命周期规则转入更便宜的存储类型。客户只能查看自己工作区的请求；管理员可查看所有工作区，并能看到失败请求中未返回给客户端的上游原始回复。

Anthropic 的工作区头由选中的上游 Key 配置决定，调用者不能覆盖。`anthropic-beta` 支持经过核对的单模型能力，未知 beta 和 `fallbacks` 会在转发及额度预留前明确拒绝；Anthropic SDK 的 `?beta=true` 在 Messages 和 Token 计数上被接受。完整支持列表、后台设置及 SDK 示例见 [Anthropic 接入说明](docs/anthropic-compatibility.md)。

## DeepSeek 官方 API

DeepSeek 模型由 DeepSeek 官方 API 提供服务，请求由 DeepSeek 在中华人民共和国境内按其条款与隐私政策处理。RelayPine 与 DeepSeek 没有合作关系。

- **计价**：空闲时段为高峰价的一半。高峰时段为周一至周五 UTC 01:00–04:00 与 06:00–10:00（北京时间 9:00–12:00、14:00–18:00），中国法定节假日除外；周末全天为空闲时段，调休上班日也一样；节假日期间不属于法定节假日的工作日调休放假日按高峰价计费。请求从开始前一分钟到结束后一分钟都不在高峰时段内才按空闲价结算，预留始终按高峰价。网关每 6 小时核对 DeepSeek 价格页，不再一致时暂停空闲价：全部按高峰价结算，客户只看到高峰价。成本按 DeepSeek 美元价记录，人民币充值账户的记录成本只是估算。手动定价会同时取消客户售价和上游成本的空闲价。
- **行为差异**：Responses 无状态，`previous_response_id` 被拒绝，续接时把之前的输出项放回 `input`；`deepseek-v4-pro` 只读取文本，图片以 `[Unsupported Image]` 送达；实时联网搜索、不是 `{"level":"low"}` 的 `safety_check` 和不是 `{"enabled":false}` 的 `title` 因无法限定成本而被拒绝，图像生成和 Flex 因 DeepSeek 不提供而被拒绝；未写输出上限的请求按思考模式取 8,192 / 65,536 / 131,072，Messages 未关闭思考时按 DeepSeek 输出上限（393,216 与模型上游输出上限中的较大者）预留。长请求建议流式，单个 DeepSeek 请求最长 90 分钟。
- **编程 Agent**：单个请求上限 2 MiB，约 30 万–60 万 Token，自动压缩阈值请设在 30 万 Token 以下，不使用 `[1m]` 后缀。Claude Code 会把粘贴的截图发给当前模型，因此默认全部使用支持图片的 `deepseek-flash`（包括后台任务使用的小模型 `ANTHROPIC_DEFAULT_HAIKU_MODEL`）；`deepseek-v4-pro` 可选作主模型，它只读取文本，图片以 `[Unsupported Image]` 送达。Claude Code 请在 `settings.json` 中禁用 WebSearch 工具（`"permissions": {"deny": ["WebSearch"]}`）。Codex 默认的缓存模式搜索工具会在转发前移除，只有实时联网搜索被拒绝，所以 `web_search = "disabled"` 可以省略；以 `--yolo` 或其他完全访问沙箱运行时 Codex 默认使用实时搜索，这时请保留该设置或改为 `"cached"`。DeepSeek 的 Codex 模型目录（包括 `multi_agent_version`）可以原样使用。

配置步骤、拒绝消息、预留示例、Claude Code 与 Codex 配置、合规说明和运维命令见 [DeepSeek 接入说明](docs/deepseek-compatibility.md)。

## 上游自动发现

验证只调用模型和配置查询接口，不发起付费生成。OpenAI 与 Anthropic 均支持读取模型列表；官方 Anthropic 在 Key 权限允许时，还会读取工作区和模型组的配置限额。DeepSeek 只调用免费的模型列表和余额接口，返回每个模型的最大输出、上下文窗口和是否支持图片。第三方 host 使用兼容的模型列表接口，不尝试官方组织管理接口；不支持发现的服务仍可在高级设置中手动保存。

限额显示为“上游导入”或“本地默认”。当前调度对一把 Key 使用统一的 RPM/TPM，因此导入时采用可用模型组、组织及工作区限额的保守最小值，输入和输出 token 上限也按更低者约束组合 token。没有可靠限额时使用 60 RPM、100,000 TPM、并发 10 的本地保护值，这不是上游能力保证。未知归属的 Key 默认共享同一 endpoint 的额度组；已识别组织的 Key 使用组织共享组，可在高级设置调整。DeepSeek 不公布按 Key 的限额、只按账户限制并发（deepseek-flash 2,500、deepseek-v4-pro 500），所以 DeepSeek Key 默认不设额度组，由管理员把同一账户的 Key 放进同一组。

发现结果不会自动发布模型或增加余额，参考定价在导入预览阶段独立获取，也不会把模型列表接口的限速误当作推理限额。模型可见不代表余额充足或所有调用能力都可用。OpenAI 完整项目限额接口需要 Admin Key；本流程不要求保存额外的管理员凭据。

验证 Key 后还需在 **Models & rates** 选中模型并批量导入。客户端 `/v1/models` 只列出本地已启用、协议匹配且权限允许的模型；本地目录没有模型时，两条协议路由都会返回空列表。导入遇到新识别的 Anthropic 工作区时，须明确保存到该上游凭据，再继续导入。整批先校验再创建，已有模型跳过；失败可重试，不会覆盖已有价格或修改访问权限。

## 用量与额度

启用的模型必须按费率计费。批量导入从官方公开价表获取标准参考价（文本模型及其长 prompt 加价，GPT Image 图像模型的文本输入、图像输入和图像输出价格，以及 DeepSeek 价格页的高峰价与空闲价），显示来源和检查时间；模型列表 API 本身不返回这些单价。更新入口先展示旧价与新价，选中后按模型版本应用，防止覆盖并发编辑。参考价不是账号专属合同价格；在常规路线中，自动官方参考价只适用于对应官方上游（已配置的备用通道也可承接 OpenAI 和 Anthropic 模型，但不承接 DeepSeek 模型）。

由备用通道完成的请求按模型的正常售价向客户计费；上游成本按模型的上游成本价估算记录，备用通道的消费上限在 OpenRouter 或 ZenMux 账户中设置。被拒绝的尝试没有上游成本，管理员的请求记录会列出每一条尝试过的通道。

历史“仅记录用量”请求保留原始快照，不追溯扣款；迁移模型只影响后续请求。没有可靠价格的模型保持禁用等待定价，不默认为免费。鉴权、RPM、TPM、并发、上游预算、输出上限和固定代理规则继续执行。启用前，销售和成本的输入/输出费率须全部为正数。

保留整数 micro-USD 账本、模型价格快照、请求前预留与请求后结算，以及独立的上游成本预算。图片请求在原文本/请求体保守估算中只扣除已验证图片的 base64 逻辑长度，再按每图 `2 * ceil(width / 28) * ceil(height / 28) + 256` 加入图片上界（DeepSeek 模型每图按 1,025 Token）；同一图片上界用于金额预留、预留时的长上下文计价判断和 TPM 准入（TPM 准入中的文本按约每 4 字节 1 个 Token 估算，而不是保守上界），最终按上游可信 usage 结算。这不会放宽 2 MiB 请求上限。显式 `count_tokens` 请求不收取 RelayPine 金额费用，但仍受权限和容量检查；网关不会在生成前自动额外调用它。

**限流。** 请求按贴近实际的 Token 估算计入租户、访问 Key、上游 Key 和额度组当分钟的计数：文本约每 4 字节 1 个 Token，加上每张图片的上界和输出上限。计数低于 TPM 时就放行，因此单个大请求在空闲的 Key 上也能执行，之后的请求等到下一分钟或前面的请求结算。请求结算后，估算改为实际用量；拒绝了该请求的通道全额退回估算。服务商因某个模型的限额返回 429 时，只在该 Key 上暂停这个模型（按 Retry-After），其他模型照常使用这把 Key；计费、额度或消费上限类的拒绝会让整把 Key 暂停至少五分钟。DeepSeek 的 429 表示账户并发已满，在该 Key 和额度组上暂停该模型（按 Retry-After，没有时 5 秒）；402 表示余额不足，只暂停这把 Key 至少五分钟。Token 按各服务商自己的方式计数：OpenAI 计入全部输入（含缓存）和输出；Anthropic 分开限制输入（ITPM）和输出（OTPM），未缓存输入和缓存写入计入，缓存读取（Claude Haiku 3.5 除外）、输出和 `max_tokens` 不计入。因此 Anthropic Key 的 TPM 就是它的 ITPM，输出限额由 Anthropic 自己执行。本地默认值只用于不知道真实限额的 Key。OpenAI 和 Anthropic 在每个响应里报告该 Key 的每分钟限额，Upstreams 页会按 Key 和模型显示最近一次报告的值，与本地限额并列；请按服务商的实际额度设置每把上游 Key 的限额，尤其是发送长上下文的 Agent，否则 100,000 TPM 的 Key 同一时间大约只能执行一个这样的请求。每个工作空间另有每分钟请求数和并发请求数上限，由它的所有 API Key 共用，在 Routing 页设置。默认的 120 和 10 对同时运行多个请求的 Agent 偏低。429 会说明拒绝请求的是哪个上限：工作空间的上限、API Key 的每分钟请求数，或上游容量（`All eligible upstream capacity is in use`）。`Retry-After` 给出该上限何时再有空位。

**输出上限。** 请求未写输出上限时，网关按模型配置的输出上限补上：Chat Completions 为 `max_completion_tokens`（发往备用通道为 `max_tokens`），Responses 为 `max_output_tokens`，Messages 为 `max_tokens`。该上限也决定余额预留。OpenAI 自己的限流也会计入请求里的输出上限，因此大流量调用最好写上合理的上限。DeepSeek 模型改按思考模式补上默认值，输出上限最高可设为 393,216 与模型上游输出上限中的较大者。

**长 prompt。** 部分模型在 prompt 较长时收更高价格：OpenAI 的 gpt-6.x、gpt-5.6、gpt-5.5、gpt-5.4（mini、nano 除外）超过 272K 输入 Token，Claude Haiku 5.5 超过 100K Token。参考价导入时会一并写入这些长上下文价格，手动定价的模型也可以由管理员填写。prompt（含缓存读取和写入）超过阈值的请求，与服务商一样整单按长上下文价格计费，请求记录中会标出。请求的输入上界超过阈值时，余额预留也按长上下文价格计算。其他模型（包括 DeepSeek 模型）在其接受的所有 prompt 长度下只有一个价格。参考价保存于长上下文价格记录之前的模型，会拒绝输入上界超出标准价范围的请求，直到应用一次 **Update reference prices**。

**Flex 处理。** 参考价导入时一并写入 OpenAI 的 Flex 价格（包括长上下文的 Flex 价格）。在记录 Flex 价格之前保存参考价的模型会拒绝 `service_tier: "flex"`，直到应用一次 **Update reference prices**。手动定价的模型没有 Flex 价格。

内部额度调整要求原因并记录操作者。该机制用于预算和使用控制，不会发起外部扣款。

没有在线充值、支付订单操作、退款、支付 webhook 或支付 worker。历史支付表和历史资金记录保留以避免破坏已有数据，当前服务不再写入或处理外部付款。详见[用量与额度说明](docs/commercial-billing.md)。

## 验证

```sh
make check
make test
make build
make test-integration
```

本地集成测试默认创建独立 `relaypine_test` 数据库，不使用应用库执行访问策略迁移测试。也可显式提供 `MYSQL_TEST_DSN` 和 `REDIS_TEST_ADDR` 指向专用测试服务。测试按包顺序执行，避免固定管理员身份跨测试包冲突；未配置测试服务时，直接运行 Go 测试会明确跳过相关集成用例。调用真实服务商的可选测试（包括 DeepSeek 的 `RELAYPINE_LIVE_DEEPSEEK_KEY`）见 [运维说明](docs/operations.md)。

## 代码结构

- `apps/console`：Next.js、HeroUI、邮箱登录、用户与管理控制台、代码实现的交互路由演示。
- `services/gateway`：Go 转发、租户访问控制、参考价格、加密存储、限流和用量结算。
- `contracts/http.md`：接口契约。
- [运维说明](docs/operations.md)、[架构说明](docs/architecture.md)、[开发阶段](docs/implementation-plan.md)、[DeepSeek 接入说明](docs/deepseek-compatibility.md)。

部署后验证实际邮件投递、真实上游与代理、备份恢复和监控。邮箱验证不赋予管理权限，也不会增加钱包余额。

## 开源与贡献

本项目采用 [MIT 许可证](LICENSE)。欢迎通过 [GitHub Issues](https://github.com/ufcenterxyz/relaypine.com/issues) 反馈问题，贡献前请阅读 [贡献指南](CONTRIBUTING.md)。漏洞请通过 [私密安全报告](https://github.com/ufcenterxyz/relaypine.com/security/advisories/new) 提交，详见 [安全政策](SECURITY.md)。

开源代码可自行部署，支持独立客户账号与单管理员后台；不包含团队角色或在线支付服务。

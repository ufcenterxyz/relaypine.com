import type { modelsEn } from "./models-en";

// Copy that belongs to the models area only. Shared copy lives in ../zh.ts.
export const modelsZh: Record<keyof typeof modelsEn, string> = {
  description: "你的工作空间可调用的模型，以及按每百万 Token 美元计费的费率。",
  searchPlaceholder: "按名称或 ID 搜索模型",
  ratesHelpTitle: "费率、限制与计价档位",
  maxOutput: "最大输出 {tokens}",
  maxOutputHelp: "网关为此模型请求的最大输出 Token 数。请求超过此数量将被拒绝。",
  tiersNote:
    "带长上下文、Flex 或空闲时段价格的模型会有“计价档位”按钮，里面是这些费率。按“输入”排序时使用标准输入费率。",
  pricingTiers: "计价档位",
  pricingTiersFor: "{model} 的计价档位",
  tierHelp: "关于 {model} 的 {tier}",
  flexHelp:
    "Flex 是 OpenAI 速度较慢但费率更低的处理档位。在 Responses 或 Chat Completions 中用 {tier} 申请。OpenAI 容量不足时可能拒绝；被拒绝的请求不计费。",
  flexLimit: "Flex 仅对不超过 {tokens} Token 的 prompt 计价，更长的 Flex prompt 会被拒绝。",
  flexLongHelp: "prompt 超过阈值时，整个 Flex 请求（包括输出）都按这里的价格计费。",
  offPeakHelp: "DeepSeek 在空闲时段按高峰价格的一半计费。预留金额始终按高峰价格计算。",
  checked: "费率核对于 {date}",
  viewUsage: "查看用量",
  viewUsageFor: "查看 {model} 的用量",
  callModel: "调用此模型",
  callModelFor: "调用 {model}",
  copyID: "复制模型 ID {model}",
  noKeysTitle: "创建 API 密钥后才能调用这些模型",
  noKeysBody: "你的工作空间还没有 API 密钥。先创建一个，再把 SDK 指向 API 地址和此页面上的模型 ID。",
  emptyBody: "为你的工作空间启用模型后，它们会显示在这里。",
  filteredBody: "没有模型匹配当前的搜索和提供商筛选。",
  footer: "这些模型的用量从你的 RelayPine 余额中扣除。",
};

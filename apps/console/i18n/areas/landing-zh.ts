import type { landingEn } from "./landing-en";
// The Chinese twin of the landing area's own copy; ../zh.ts holds the shared
// strings. Both dictionaries carry the same keys, so the type keeps them equal.
export const landingZh: Record<keyof typeof landingEn, string> = {
  skipToContent: "跳到主要内容",
  language: "语言",
  seeQuickstart: "查看快速接入",
  zeroBalance: "新工作空间的初始余额为 $0.00，需要管理员充值后才能发起请求。",
  sourceLicense: "MIT 许可",
};

import type { landingEn } from "./landing-en";

// Copy that belongs to the landing area only. Shared copy lives in ../zh.ts.
export const landingZh: Record<keyof typeof landingEn, string> = {
  skipToContent: "跳到主要内容",
  mainNav: "主导航",
  seeQuickstart: "查看快速接入",
  // One line per span: each fits the headline column at every width, so no
  // span wraps and leaves an orphan word on a line of its own.
  heroTitle: "OpenAI、Claude\n与 DeepSeek\n统一 API 网关。",
  // The closing call to action, for a visitor who already has a session: the
  // line under the heading must not tell them to sign in again.
  startDescriptionSignedIn: "打开控制台，创建 API 密钥并设置 API 地址。",
  // The one place the landing page says what a new workspace costs.
  zeroBalance: "新工作空间的余额为 $0.00。需要管理员充值后才能发起请求。",
  sourceLicense: "MIT 许可",
  // {time} is m:ss, the same shape as the expiry countdown above the button.
  resendIn: "{time} 后可重新发送",
  // The simulator names the key from stage 3, so the line under it has to say
  // what is happening at stage 3 rather than repeat the wait.
  decisionSelected: "已选中，正在分发…",
};

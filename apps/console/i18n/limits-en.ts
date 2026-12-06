export const limitsEn = {
  limits: "Limits",
  reportedTitle: "Reported by the provider on {date}. Set this key's limits to match its tier.",
  anthropicTPM: "Enter Anthropic's input tokens per minute (ITPM). As at Anthropic, cache reads and output don't count.",
} as const;

type Widen<T> = T extends string ? string : { [K in keyof T]: Widen<T[K]> };
export type LimitsCopy = Widen<typeof limitsEn>;

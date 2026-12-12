// Copy that belongs to the routing area only. Shared copy lives in ../en.ts.
// Every rule here was read from services/gateway/internal/relay/handler.go
// (the candidate sort) and limiter.go (the load score).
export const routingEn = {
  pageDescription: "Applies to every workspace in this deployment.",
  strategyBody:
    "Ranks the eligible credentials for each request and tries them in that order.",
  leastLoadRule:
    "Picks the credential whose busiest limit (requests per minute, tokens per minute or requests in flight) is least used.",
  leastLoadWhen:
    "Best when credentials are similar in size and you want even wear.",
  highestBalanceRule:
    "Picks the credential that has the most of its local budget cap left. A credential already at one of its own rate limits ranks below the others. The cap is the one you set on the credential in Upstreams, not the provider's account balance. Credentials with no cap count as unlimited and are picked first.",
  highestBalanceWhen:
    "Best when one credential is close to its cap and should be saved.",
  balancedRule:
    "Adds the share of the local budget cap already spent to the load, so a credential near its cap is used last.",
  balancedWhen:
    "Best when credentials differ in both size and budget.",
  tieNote:
    "Ties go to the credential with the higher Priority, then the lower credential ID. Backup routes are always tried after every primary route, in Priority order.",
  // What happens over a limit is the same for both fields, so it is said once,
  // under the heading; the fields carry their ranges only.
  limitsConsequence:
    "Over the limit the gateway answers HTTP 429 with Retry-After.",
  rpmHelp: "1 to 100,000 per workspace.",
  concurrencyHelp: "1 to 1,000 requests in flight.",
  // The note under the explainer, when one backup provider is configured.
  // Both supported providers are named by backupEn.routingBody.
  backupNote:
    "{providers} takes a request only after every official route has failed or is unavailable, in the order set under Upstreams.",
  rpmError: "Requests per minute must be a whole number from 1 to 100,000.",
  concurrencyError:
    "Concurrent requests must be a whole number from 1 to 1,000.",
  unsaved: "Unsaved changes",
  allSaved: "All changes saved",
  discard: "Discard",
  selectedStrategy: "Selected strategy",
  pipelineBody: "Only eligible credentials enter the routing pool.",
  eligibilityBody:
    "Enabled credential and host · model access · budget not exhausted",
  leastLoadSelect: "Lowest load — the credential with the most free capacity",
  highestBalanceSelect:
    "Highest remaining budget — the credential with the most of its local budget cap left",
  balancedSelect:
    "Balanced — load plus the share of the local budget cap already spent",
  eligibilityNote:
    "A credential is eligible when it and its host are enabled, it may serve the model, and its local budget cap is not spent. A credential in cooldown ranks last, and one at its own rate limit ranks lower. Credentials in the same rate limit group share capacity.",
} as const;
export type routingCopy = typeof routingEn;

import type { ApiProtocol, Endpoint, Model, OfficialVendor, RequestLog } from "./types";
import { t, ds, up } from "@/i18n";

// The vendors whose official APIs RelayPine routes to. OpenAI and Anthropic
// are also the two client protocols; DeepSeek serves both with one key.
export const vendorLabels = (): Record<OfficialVendor, string> => ({
  openai: t.openai,
  anthropic: t.anthropic,
  deepseek: ds.vendor,
});

const isVendor = (value: string): value is OfficialVendor => value === "openai" || value === "anthropic" || value === "deepseek";
const isProtocol = (value: string): value is ApiProtocol => value === "openai" || value === "anthropic";

// A provider value as a vendor; anything unknown reads as OpenAI, as the
// console did before DeepSeek.
export const vendorOf = (provider: string): OfficialVendor => (isVendor(provider) ? provider : "openai");
export const vendorLabel = (provider: string) =>
  provider === "bailian" ? up.bailianHost : vendorLabels()[vendorOf(provider)];

export const beijingWorkspace = (url: string) =>
  /^https:\/\/ws-[a-z0-9]{1,60}\.cn-beijing\.maas\.aliyuncs\.com\/apps\/anthropic$/.test(url);

// DeepSeek's official API: one key reaches both formats at fixed addresses,
// with Bearer authentication on both.
export const deepSeekAddresses = {
  openai: "https://api.deepseek.com",
  anthropic: "https://api.deepseek.com/anthropic",
} as const;
export const deepSeekOutputLimit = 393216;

export const isDeepSeekModel = (model?: Pick<Model, "provider">) => model?.provider === "deepseek";
export const isDeepSeekEndpoint = (endpoint?: Pick<Endpoint, "provider">) => endpoint?.provider === "deepseek";

// The upstream IDs DeepSeek models may use, as the gateway checks them.
export const deepSeekModelID = (id: string) => /^deepseek-[a-z0-9][a-z0-9.-]{0,62}$/.test(id);

// A base URL at DeepSeek's API host, whatever its scheme, port or path; the
// host compares case-insensitively without one trailing dot.
export function deepSeekHost(base: string) {
  try {
    return new URL(base).hostname.toLowerCase().replace(/\.$/, "") === "api.deepseek.com";
  } catch {
    return false;
  }
}

// An OpenAI- or Anthropic-provider host that points at DeepSeek's API
// without the DeepSeek official preset. It cannot be saved enabled.
export const isLegacyDeepSeekHost = (endpoint: Endpoint) =>
  endpoint.role !== "backup" && (endpoint.provider === "openai" || endpoint.provider === "anthropic") && deepSeekHost(endpoint.base_url);

// The official API a primary endpoint reaches, as the gateway computes it.
export function officialVendor(endpoint?: Endpoint): OfficialVendor | undefined {
  if (!endpoint || endpoint.role === "backup") return undefined;
  if (endpoint.official) return endpoint.official;
  return endpoint.provider === "deepseek" ? "deepseek" : undefined;
}

// The host a new key goes to unless the operator picks another: an enabled
// OpenAI or Anthropic official host, as before DeepSeek, then any other
// enabled host, and DeepSeek official only when no other host is enabled.
// Verifying sends the key to that host, so an OpenAI or Anthropic key pasted
// without choosing one never reaches DeepSeek.
export function defaultKeyHost(endpoints: Endpoint[]): Endpoint | undefined {
  // A workspace credential must be deliberately assigned to its own host.
  const choices = endpoints.filter((endpoint) => endpoint.provider !== "bailian");
  const enabled = choices.filter((endpoint) => endpoint.enabled);
  const officialOpenAIOrAnthropic = (endpoint: Endpoint) => {
    const vendor = officialVendor(endpoint);
    return vendor === "openai" || vendor === "anthropic";
  };
  return (
    enabled.find(officialOpenAIOrAnthropic) ||
    enabled.find((endpoint) => !isDeepSeekEndpoint(endpoint)) ||
    enabled[0] ||
    choices[0]
  );
}

// The request record distinguishes DeepSeek official from Bailian even if
// its credential or model has since changed.
export const servedByDeepSeek = (request: Pick<RequestLog, "vendor">) => request.vendor === "deepseek";

// Whether any model carries DeepSeek's off-peak price. Customers get none
// while the gateway's off-peak check is suspended, and then every DeepSeek
// request bills at peak, so there are no price periods to explain.
export const offPeakPriced = (models: Model[]) => models.some((model) => isDeepSeekModel(model) && !!model.off_peak);

const presetNames = (): Partial<Record<string, string>> => ({
  deepseek: ds.hostPreset,
  bailian: up.bailianHost,
});

// A new host's name after its provider changes to another preset. No name,
// or any preset's own default name, becomes the new preset's default name
// (none for most providers); a name the operator typed stays. Any preset's
// name counts, not only the previous provider's, because the provider can
// be cleared between two choices.
export function hostNameAfterPreset(name: string, to: string) {
  const typed = name.trim();
  const presets = presetNames();
  return !typed || Object.values(presets).includes(typed) ? (presets[to] ?? "") : name;
}

// The client protocols that serve a model: both for a DeepSeek model, its
// provider otherwise.
export function protocolsOf(model: Pick<Model, "provider" | "protocols">): ApiProtocol[] {
  const listed = (model.protocols ?? []).filter(isProtocol);
  if (listed.length) return listed;
  if (model.provider === "deepseek") return ["openai", "anthropic"];
  return isProtocol(model.provider) ? [model.provider] : [];
}

// The client protocols an endpoint can carry.
export function endpointProtocols(endpoint: Endpoint): ApiProtocol[] {
  if (endpoint.provider === "bailian") return ["anthropic"];
  if (endpoint.role === "backup" || endpoint.provider === "deepseek") return ["openai", "anthropic"];
  return isProtocol(endpoint.provider) ? [endpoint.provider] : [];
}

const allowed = (list: string[], id: string) => !list.length || list.includes("*") || list.includes(id);

// Whether a primary endpoint may carry a model for some protocol, by the
// gateway's routing rules: DeepSeek models only on DeepSeek endpoints with a
// deepseek-* upstream, nothing else on a DeepSeek endpoint, only deepseek-*
// upstreams on a legacy host at DeepSeek's address, a reference price pinned
// to its vendor's official endpoint, and the allowlist.
export function routable(model: Model, endpoint: Endpoint) {
  if (endpoint.role === "backup") return false;
  const served = protocolsOf(model).some((protocol) => endpointProtocols(endpoint).includes(protocol));
  if (!served) return false;
  const vendor = officialVendor(endpoint);
  const reference = model.pricing_reference ? model.pricing_reference.provider || model.provider : undefined;
  if (endpoint.provider === "bailian") {
    return isDeepSeekModel(model) && model.id === "deepseek-flash" &&
      model.upstream_model === model.id && endpoint.auth_mode === "bearer" &&
      beijingWorkspace(endpoint.base_url) && endpoint.models.length === 1 &&
      endpoint.models[0] === model.id &&
      (!reference || (reference === "deepseek" && model.pricing_reference?.model === model.id));
  }
  if (isDeepSeekModel(model)) {
    if (vendor !== "deepseek" || !deepSeekModelID(model.upstream_model)) return false;
    if (reference && reference !== "deepseek") return false;
  } else if (vendor === "deepseek") {
    return false;
  } else if (deepSeekHost(endpoint.base_url) && !deepSeekModelID(model.upstream_model)) {
    return false;
  } else if (reference && vendor !== reference) {
    return false;
  } else if ((vendor === "openai" || vendor === "anthropic") && deepSeekModelID(model.upstream_model)) {
    return false;
  }
  return allowed(endpoint.models, model.id) || allowed(endpoint.models, model.upstream_model);
}

import { backupRoutes, isBackup } from "./backups";
import { localBudgetLeft } from "./credential-budget";
import { needsPricing, routesImages } from "./model-rates";
import type { Credential, Model, Snapshot } from "./types";
import { routable } from "./vendors";

// These are snapshot candidates for a fresh request, before admission,
// reservation, rate limiting or any call to the upstream.
export function upstreamRoutes(state: Snapshot) {
  const enabledProxies = new Set(
    state.proxies?.filter((proxy) => proxy.enabled).map((proxy) => proxy.id),
  );
  const hosts = new Map(state.endpoints?.map((host) => [host.id, host]));
  const eligible = (key?: Credential) =>
    !!key?.enabled &&
    !!key.masked_key &&
    !!hosts.get(key.endpoint_id)?.enabled &&
    (!key.proxy_id || enabledProxies.has(key.proxy_id)) &&
    localBudgetLeft(key) > 0;
  const backups = backupRoutes(state.endpoints, state.credentials).filter(
    (route) => eligible(route.credential),
  );
  const primary = (state.credentials ?? []).filter(
    (key) => eligible(key) && !isBackup(hosts.get(key.endpoint_id)),
  );
  const available = new Set<string>();
  const unrouted = new Set<string>();
  const coverage = state.models.filter((model) => model.enabled).map((model) => {
    const keys = model.billing_mode === "usage_only" || needsPricing(model)
      ? []
      : primary.filter((key) => {
          const host = hosts.get(key.endpoint_id);
          return host && routable(model, host);
        });
    for (const key of keys) available.add(key.id);
    if (!keys.length) unrouted.add(model.id);
    return { model, keys };
  });
  return { primary, coverage, available, unrouted, backups };
}

// relay.BackupModel accepts these IDs for stateless Chat Completions and
// Messages. A catalog match or capacity cannot be inferred from the snapshot.
const claudeAliases = new Set([
  "claude-haiku-4-5-20251001",
  "claude-sonnet-4-5-20250929",
  "claude-opus-4-5-20251101",
]);
export function supportsBackup(model: Model) {
  if (model.kind === "image" || routesImages(model)) return false;
  const id = model.upstream_model;
  if (model.provider === "openai")
    return /^(?:gpt-[a-z0-9.-]+|o[0-9]+(?:-[a-z0-9]+)*)$/.test(id);
  return model.provider === "anthropic" &&
    (claudeAliases.has(id) || /^claude-[a-z]+-[0-9]{1,2}(?:-[0-9]{1,2})?$/.test(id));
}

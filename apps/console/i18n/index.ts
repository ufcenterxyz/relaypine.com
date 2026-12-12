import { gatewayEn } from "./areas/gateway-en";
import { gatewayZh } from "./areas/gateway-zh";
import { en } from "./en";
import { zh } from "./zh";
import { consoleEn } from "./console-en";
import { consoleZh } from "./console-zh";
import { statusEn } from "./status-en";
import { statusZh } from "./status-zh";
import { requestDetailEn } from "./request-detail-en";
import { requestDetailZh } from "./request-detail-zh";
import { authEn } from "./auth-en";
import { authZh } from "./auth-zh";
import { marketing } from "./marketing-en";
import { marketingZh } from "./marketing-zh";
import { routingDemo } from "./routing-demo-en";
import { routingDemoZh } from "./routing-demo-zh";
import { pricingEn } from "./pricing-en";
import { pricingZh } from "./pricing-zh";
import { backupEn } from "./backup-en";
import { backupZh } from "./backup-zh";
import { deepseek } from "./deepseek-en";
import { deepseekZh } from "./deepseek-zh";
import { limitsEn } from "./limits-en";
import { limitsZh } from "./limits-zh";
import { imageEn } from "./image-en";
import { imageZh } from "./image-zh";
import { longContextEn } from "./long-context-en";
import { longContextZh } from "./long-context-zh";
import { flexEn } from "./flex-en";
import { flexZh } from "./flex-zh";
import { overviewEn } from "./areas/overview-en";
import { overviewZh } from "./areas/overview-zh";
import { keysEn } from "./areas/keys-en";
import { keysZh } from "./areas/keys-zh";
import { modelsEn } from "./areas/models-en";
import { modelsZh } from "./areas/models-zh";
import { modelsAdminEn } from "./areas/modelsAdmin-en";
import { modelsAdminZh } from "./areas/modelsAdmin-zh";
import { usageEn } from "./areas/usage-en";
import { usageZh } from "./areas/usage-zh";
import { billingEn } from "./areas/billing-en";
import { billingZh } from "./areas/billing-zh";
import { upstreamsEn } from "./areas/upstreams-en";
import { upstreamsZh } from "./areas/upstreams-zh";
import { proxiesEn } from "./areas/proxies-en";
import { proxiesZh } from "./areas/proxies-zh";
import { routingEn } from "./areas/routing-en";
import { routingZh } from "./areas/routing-zh";
import { customersEn } from "./areas/customers-en";
import { customersZh } from "./areas/customers-zh";
import { landingEn } from "./areas/landing-en";
import { landingZh } from "./areas/landing-zh";
import { shellEn } from "./areas/shell-en";
import { shellZh } from "./areas/shell-zh";

// The one place that imports a dictionary. Every component reads its copy
// through the live bindings below, so a change of locale is a change of one
// module variable and no component has to know which language it renders in.
//
// Each binding is a Proxy over the active locale's dictionary object: a
// property is read when it is used, never when the module is imported, so a
// module-scope helper keeps its signature and a component keeps reading
// `t.key`. A module-scope *constant* that captured a string at import time
// would stay in the first locale; build such values inside the component or
// make them functions.
export type Locale = "en" | "zh";

const english = {
  t: en,
  c: consoleEn,
  s: statusEn,
  d: requestDetailEn,
  w: authEn,
  m: marketing,
  rd: routingDemo,
  p: pricingEn,
  b: backupEn,
  ds: deepseek,
  lm: limitsEn,
  im: imageEn,
  lc: longContextEn,
  fx: flexEn,
  o: overviewEn,
  gw: gatewayEn,
  k: keysEn,
  mdl: modelsEn,
  ma: modelsAdminEn,
  u: usageEn,
  bl: billingEn,
  up: upstreamsEn,
  px: proxiesEn,
  rt: routingEn,
  cu: customersEn,
  l: landingEn,
  sh: shellEn,
};

type English = typeof english;
type Namespace = keyof English;

// Every Chinese twin is typed against its English twin in its own file, so a
// missing or mistyped key is a compile error there; here they only have to be
// the same namespaces.
const chinese: Record<Namespace, object> = {
  t: zh,
  c: consoleZh,
  s: statusZh,
  d: requestDetailZh,
  w: authZh,
  m: marketingZh,
  rd: routingDemoZh,
  p: pricingZh,
  b: backupZh,
  ds: deepseekZh,
  lm: limitsZh,
  im: imageZh,
  lc: longContextZh,
  fx: flexZh,
  o: overviewZh,
  gw: gatewayZh,
  k: keysZh,
  mdl: modelsZh,
  ma: modelsAdminZh,
  u: usageZh,
  bl: billingZh,
  up: upstreamsZh,
  px: proxiesZh,
  rt: routingZh,
  cu: customersZh,
  l: landingZh,
  sh: shellZh,
};

const dictionaries: Record<Locale, Record<Namespace, object>> = {
  en: english,
  zh: chinese,
};

// The server renders English; the client switches it during the render that
// follows a locale change (see LocaleProvider in app/providers.tsx).
let active: Locale = "en";

export function setLocale(next: Locale): void {
  active = next;
}

function live<K extends Namespace>(name: K): English[K] {
  const read = () => dictionaries[active][name];
  return new Proxy({} as English[K], {
    get: (_target, property) => Reflect.get(read(), property),
    has: (_target, property) => Reflect.has(read(), property),
    ownKeys: () => Reflect.ownKeys(read()),
    getOwnPropertyDescriptor: (_target, property) => {
      const descriptor = Reflect.getOwnPropertyDescriptor(read(), property);
      // The target is empty, so a key the dictionary has must be reported as
      // configurable or the Proxy invariants reject it.
      return descriptor ? { ...descriptor, configurable: true } : undefined;
    },
  });
}

/** Shared copy. */
export const t = live("t");
/** Console shell and shared console copy. */
export const c = live("c");
/** The one status vocabulary. */
export const s = live("s");
/** Request detail. */
export const d = live("d");
/** Sign-in dialog. */
export const w = live("w");
/** Landing page. */
export const m = live("m");
/** Routing simulator. */
export const rd = live("rd");
/** Reference prices. */
export const p = live("p");
/** Backup routes. */
export const b = live("b");
/** DeepSeek. */
export const ds = live("ds");
/** Provider-reported limits. */
export const lm = live("lm");
/** Image models. */
export const im = live("im");
/** Long context rates. */
export const lc = live("lc");
/** Flex. */
export const fx = live("fx");
/** Overview area. */
export const o = live("o");
export const gw = live("gw");
/** API keys area. */
export const k = live("k");
/** Models & rates area, customer surface. */
export const mdl = live("mdl");
/** Models & rates area, admin surface. */
export const ma = live("ma");
/** Usage area. */
export const u = live("u");
/** Balance & ledger area. */
export const bl = live("bl");
/** Upstreams area. */
export const up = live("up");
/** Egress proxies area. */
export const px = live("px");
/** Routing area. */
export const rt = live("rt");
/** Workspaces area. */
export const cu = live("cu");
/** Landing area. */
export const l = live("l");
/** Shell area. */
export const sh = live("sh");

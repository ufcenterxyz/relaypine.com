import { t } from "@/i18n";

// Every number, amount and time the console prints goes through here, so one
// change of locale or precision changes every page at once.
export type FormatLocale = "en-US" | "zh-CN";

let locale: FormatLocale = "en-US";

export function setFormatLocale(next: FormatLocale): void {
  locale = next;
}

export function getFormatLocale(): FormatLocale {
  return locale;
}

const usd = (value: number, maximumFractionDigits: number) =>
  new Intl.NumberFormat(locale, {
    style: "currency",
    currency: "USD",
    minimumFractionDigits: 2,
    maximumFractionDigits,
  }).format(value);

// A balance or a charge: two decimals, unless the amount is below one cent and
// not zero, where two decimals would print "$0.00" for a real charge.
export function money(micros: number): string {
  const value = (micros || 0) / 1e6;
  const magnitude = Math.abs(value);
  return usd(value, magnitude > 0 && magnitude < 0.01 ? 6 : 2);
}

// A rate or a recorded cost: the exact amount, two to six decimals.
export function moneyExact(micros: number): string {
  return usd((micros || 0) / 1e6, 6);
}

// A rate in USD per one million tokens, padded to its column's decimals so
// the figures line up.
export function padMoney(micros: number, decimals: number): string {
  return new Intl.NumberFormat(locale, {
    style: "currency",
    currency: "USD",
    minimumFractionDigits: decimals,
    maximumFractionDigits: decimals,
  }).format((micros || 0) / 1e6);
}

// A signed amount, for the change a reference price makes.
export function signedMoney(micros: number): string {
  return new Intl.NumberFormat(locale, {
    style: "currency",
    currency: "USD",
    signDisplay: "exceptZero",
    minimumFractionDigits: 2,
    maximumFractionDigits: 6,
  }).format(micros / 1e6);
}

// An upstream balance as the provider states it: an exact decimal string in
// its own currency. It is formatted from the string, never converted to USD
// or added to RelayPine's micro-USD amounts.
export function currencyAmount(value: string, currency: string): string {
  if (!/^[0-9]{1,12}(\.[0-9]{1,6})?$/.test(value) || !/^[A-Z]{3}$/.test(currency))
    return `${value} ${currency}`;
  try {
    return new Intl.NumberFormat(locale, {
      style: "currency",
      currency,
      minimumFractionDigits: 2,
      maximumFractionDigits: 6,
    }).format(value as Intl.StringNumericLiteral);
  } catch {
    return `${value} ${currency}`;
  }
}

// Grouped digits, never compact notation: a count is read as a number.
export function count(n: number): string {
  return new Intl.NumberFormat(locale).format(n || 0);
}

export function percent(ratio: number): string {
  return new Intl.NumberFormat(locale, {
    style: "percent",
    maximumFractionDigits: 1,
  }).format(Number.isFinite(ratio) ? ratio : 0);
}

const dateTimeOptions: Intl.DateTimeFormatOptions = {
  year: "numeric",
  month: "short",
  day: "numeric",
  hour: "2-digit",
  minute: "2-digit",
  hour12: false,
};

// A list date: "Dec 6, 2026, 14:32" in the browser's time zone.
export function dateShort(iso: string): string {
  return new Date(iso).toLocaleString(locale, dateTimeOptions);
}

// A dialog timestamp: the full date with seconds and the time zone.
export function dateTime(iso: string): string {
  return new Date(iso).toLocaleString(locale, {
    ...dateTimeOptions,
    second: "2-digit",
    timeZoneName: "short",
  });
}

// The clock time of a moment, for "Updated 14:32".
export function timeShort(value: string | Date): string {
  return new Intl.DateTimeFormat(locale, {
    hour: "2-digit",
    minute: "2-digit",
    hour12: false,
  }).format(typeof value === "string" ? new Date(value) : value);
}

// A range of two moments, with the parts they share written once.
export function dateRange(fromIso: string, toIso: string): string {
  const from = new Date(fromIso);
  const to = new Date(toIso);
  if (!Number.isFinite(from.getTime()) || !Number.isFinite(to.getTime()))
    return `${fromIso} – ${toIso}`;
  return new Intl.DateTimeFormat(locale, dateTimeOptions).formatRange(from, to);
}

const relativeUnits: [Intl.RelativeTimeFormatUnit, number][] = [
  ["year", 31557600],
  ["month", 2629800],
  ["week", 604800],
  ["day", 86400],
  ["hour", 3600],
  ["minute", 60],
];

// "just now", "2 min. ago", "3 hr. ago". `now` is passed in by callers that
// re-render on a timer; it defaults to the current time.
export function relativeTime(iso: string, now: number = Date.now()): string {
  // Negative is the past, as Intl.RelativeTimeFormat expects.
  const seconds = Math.round((Date.parse(iso) - now) / 1000);
  if (!Number.isFinite(seconds)) return "";
  if (Math.abs(seconds) < 45) return t.justNow;
  const [unit, size] =
    relativeUnits.find(([, unitSeconds]) => Math.abs(seconds) >= unitSeconds) ??
    relativeUnits[relativeUnits.length - 1];
  const value = Math.round(seconds / size);
  return new Intl.RelativeTimeFormat(locale, {
    style: "short",
    numeric: "always",
  }).format(value || (seconds < 0 ? -1 : 1), unit);
}

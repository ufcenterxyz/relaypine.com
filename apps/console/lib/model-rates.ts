import { isImageUpstream } from "./images";
import type { Model } from "./types";

export const imageRateFields = [
  "image_input_rate",
  "image_output_rate",
  "cost_image_input_rate",
  "cost_image_output_rate",
] as const;

type RateSource = Pick<Model, "provider" | "upstream_model"> | Record<string, unknown>;

export const routesImages = (values: RateSource) =>
  isImageUpstream(String(values.provider ?? ""), String(values.upstream_model ?? ""));

// Match the gateway's enable check, including costs. Image models have no
// required text output price. The edit form uses the current upstream ID.
export const requiredRates = (values: RateSource) =>
  routesImages(values)
    ? (["input_rate", "cost_input_rate", ...imageRateFields] as const)
    : (["input_rate", "output_rate", "cost_input_rate", "cost_output_rate"] as const);

export const needsPricing = (model: Model) =>
  model.billing_mode !== "usage_only" &&
  !requiredRates(model).every((key) => (model[key] ?? 0) > 0);

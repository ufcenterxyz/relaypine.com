"use client";
import { en as t } from "@/i18n/en";
import { PageHeader } from "../shared";
import { ModelCatalog } from "./models-shared";

// The customer's view of Models & rates: the catalog, without the operator's
// row actions, import and price update.
export function Models() {
  return (
    <div className="rp-management-models">
      <PageHeader title={t.models} description={t.modelsDescription} />
      <ModelCatalog operator={false} />
    </div>
  );
}

import Image from "next/image";
import { Boxes } from "lucide-react";

export function VendorMark({ provider }: { provider: string }) {
  const name = provider === "anthropic" ? "claude" : provider;
  if (!["openai", "claude", "deepseek"].includes(name))
    return <Boxes size={16} aria-hidden />;
  return (
    <Image
      unoptimized
      width={16}
      height={16}
      alt=""
      src={`/brand/${name}.svg`}
      className={`size-4 shrink-0 object-contain ${name === "openai" ? "dark:invert" : ""}`}
    />
  );
}

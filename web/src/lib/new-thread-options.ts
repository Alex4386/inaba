import type { NewThreadDefaults, Provider } from "@/gen/inaba/v1/host_pb";
import { localPref } from "@/lib/settings";

type RecentThreadChoice = { provider: string; model?: string };

const recentThreadChoices = localPref("inaba.recentThreadChoices");

function choicesByHost(): Record<string, unknown> {
  try {
    const saved: unknown = JSON.parse(recentThreadChoices.get() ?? "{}");
    if (saved && typeof saved === "object" && !Array.isArray(saved)) return saved as Record<string, unknown>;
  } catch {
    // A bad preference is the same as a missing one.
  }
  return {};
}

export function initialThreadChoice(hostId: string, defaults?: NewThreadDefaults) {
  // An explicit project default also owns the model and other options.
  const recent = defaults?.provider ? undefined : recentThreadChoice(hostId);
  return { provider: defaults?.provider || recent?.provider || "", recent };
}

function recentThreadChoice(hostId: string): RecentThreadChoice | undefined {
  const choice = choicesByHost()[hostId];
  if (!choice || typeof choice !== "object" || !("provider" in choice) || typeof choice.provider !== "string") return;
  const model = "model" in choice && typeof choice.model === "string" ? choice.model : undefined;
  return { provider: choice.provider, model };
}

export function rememberThreadChoice(hostId: string, choice: RecentThreadChoice) {
  recentThreadChoices.set(JSON.stringify({ ...choicesByHost(), [hostId]: choice }));
}

export function newThreadProvider(providers: Provider[], picked: string) {
  return providers.find((p) => p.id === picked) ?? providers.find((p) => p.structured) ?? providers[0];
}

export function newThreadOptions(provider: Provider, chosen: Record<string, string>, recent?: RecentThreadChoice) {
  const model = recent?.provider === provider.id ? recent.model : undefined;
  return provider.options.map((option) => {
    const remembered = option.category === "model" && option.choices.some((c) => c.value === model) ? model : undefined;
    return { ...option, value: chosen[option.id] ?? remembered ?? option.value };
  });
}

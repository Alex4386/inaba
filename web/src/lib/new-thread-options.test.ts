import { create } from "@bufbuild/protobuf";
import { afterEach, expect, test, vi } from "vitest";
import { NewThreadDefaultsSchema, ProviderSchema } from "@/gen/inaba/v1/host_pb";
import { initialThreadChoice, newThreadOptions, newThreadProvider, rememberThreadChoice } from "@/lib/new-thread-options";

const claude = create(ProviderSchema, { id: "claude", structured: true });
const codex = create(ProviderSchema, {
  id: "codex",
  structured: true,
  options: [
    { id: "model-id", category: "model", value: "default", choices: [{ value: "default" }, { value: "recent" }] },
    { id: "effort", category: "thought_level", value: "low", choices: [{ value: "low" }, { value: "recent" }] },
  ],
});
const shell = create(ProviderSchema, { id: "shell", terminal: true });

afterEach(() => vi.unstubAllGlobals());

function stubStorage() {
  const storage = new Map<string, string>();
  vi.stubGlobal("localStorage", {
    getItem: (key: string) => storage.get(key) ?? null,
    setItem: (key: string, value: string) => storage.set(key, value),
  });
}

test("the last thread's choices are saved separately for each host", () => {
  stubStorage();
  expect(initialThreadChoice("a").provider).toBe("");
  rememberThreadChoice("a", { provider: "codex", model: "recent" });
  rememberThreadChoice("b", { provider: "claude", model: "sonnet" });
  const pickEachTime = create(NewThreadDefaultsSchema, {});
  expect(initialThreadChoice("a", pickEachTime)).toEqual({ provider: "codex", recent: { provider: "codex", model: "recent" } });
  rememberThreadChoice("a", { provider: "shell" });
  expect(initialThreadChoice("a").recent).toEqual({ provider: "shell", model: undefined });
  expect(initialThreadChoice("b").recent).toEqual({ provider: "claude", model: "sonnet" });
});

test("a configured project does not take its provider or model from the recent choice", () => {
  stubStorage();
  rememberThreadChoice("a", { provider: "codex", model: "recent" });
  expect(initialThreadChoice("a", create(NewThreadDefaultsSchema, { provider: "claude" }))).toEqual({ provider: "claude" });
  expect(initialThreadChoice("a", create(NewThreadDefaultsSchema, { provider: "codex" }))).toEqual({ provider: "codex" });
});

test("the picked provider comes first, then the first chat provider, then the first terminal", () => {
  expect(newThreadProvider([shell, claude, codex], "codex")).toBe(codex);
  expect(newThreadProvider([shell, claude, codex], "")).toBe(claude);
  expect(newThreadProvider([shell, claude], "codex")).toBe(claude);
  expect(newThreadProvider([shell], "codex")).toBe(shell);
  expect(newThreadProvider([], "codex")).toBeUndefined();
});

test("the remembered model must still be offered by its provider", () => {
  const values = (recent?: { provider: string; model: string }) => newThreadOptions(codex, {}, recent).map((option) => option.value);
  expect(values({ provider: "codex", model: "recent" })).toEqual(["recent", "low"]);
  expect(values({ provider: "claude", model: "recent" })).toEqual(["default", "low"]);
  expect(values({ provider: "codex", model: "removed" })).toEqual(["default", "low"]);
  expect(values()).toEqual(["default", "low"]);
});

test("an explicit model choice takes precedence over the remembered model", () => {
  const shown = newThreadOptions(codex, { "model-id": "default" }, { provider: "codex", model: "recent" });
  expect(shown[0].value).toBe("default");
});

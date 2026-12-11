import type { AuthorizationQuery } from "@/gen/inaba/v1/server_pb";
import type { MessageKey } from "@/lib/i18n";

/**
 * What a token or an OAuth grant for MCP clients may do, as the server's scope strings
 * (CreateTokenRequest in server.proto); act implies read. Each with its label and what it allows.
 */
export const scopes: { scope: string; label: MessageKey; help: MessageKey }[] = [
  { scope: "threads.read", label: "scope.read", help: "scope.readHelp" },
  { scope: "threads.act", label: "scope.act", help: "scope.actHelp" },
];
const [read, act] = scopes.map((s) => s.scope);

/** The scopes with one checked or unchecked: checking act checks read, and unchecking read unchecks act. */
export function withScope(chosen: string[], scope: string, on: boolean): string[] {
  const next = new Set(chosen);
  if (on) {
    next.add(scope);
    if (scope === act) next.add(read);
  } else {
    next.delete(scope);
    if (scope === read) next.delete(act);
  }
  // In the list's order, as the server and the other clients show them.
  return scopes.map((s) => s.scope).filter((s) => next.has(s));
}

/** Scopes as people read them, in the list's order; a scope this client does not know is shown as it is. */
export const scopeLabels = (granted: string[], t: (key: MessageKey) => string) =>
  granted.map((s) => {
    const known = scopes.find((k) => k.scope === s);
    return known ? t(known.label) : s;
  });

/** The authorization request an MCP client sent the browser with, as it came; the server checks every part. */
export function authorizationQuery(search: string): Omit<AuthorizationQuery, "$typeName"> {
  const q = new URLSearchParams(search);
  const get = (k: string) => q.get(k) ?? "";
  return {
    clientId: get("client_id"),
    redirectUri: get("redirect_uri"),
    responseType: get("response_type"),
    codeChallenge: get("code_challenge"),
    codeChallengeMethod: get("code_challenge_method"),
    scope: get("scope"),
    state: get("state"),
    resource: get("resource"),
  };
}

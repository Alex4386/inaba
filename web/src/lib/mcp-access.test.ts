import { expect, test } from "vitest";
import { authorizationQuery, scopeLabels, withScope } from "@/lib/mcp-access";

test("checking act checks read too; unchecking read unchecks act", () => {
  expect(withScope([], "threads.act", true)).toEqual(["threads.read", "threads.act"]);
  expect(withScope(["threads.read", "threads.act"], "threads.read", false)).toEqual([]);
  expect(withScope(["threads.read", "threads.act"], "threads.act", false)).toEqual(["threads.read"]);
  expect(withScope([], "threads.read", true)).toEqual(["threads.read"]);
});

test("scopes keep the list's order and drop what is unknown when chosen", () => {
  expect(withScope(["threads.act", "other"], "threads.read", true)).toEqual(["threads.read", "threads.act"]);
});

test("an unknown scope is labelled as it came", () => {
  expect(scopeLabels(["threads.read", "files.write"], (k) => `<${k}>`)).toEqual(["<scope.read>", "files.write"]);
});

test("an authorization query is passed on as it came, a missing part as empty for the server to refuse", () => {
  expect(
    authorizationQuery("?client_id=c1&redirect_uri=https%3A%2F%2Fclaude.ai%2Fcb&response_type=code&code_challenge=x&code_challenge_method=S256&scope=threads.read+threads.act&state=s"),
  ).toEqual({
    clientId: "c1",
    redirectUri: "https://claude.ai/cb",
    responseType: "code",
    codeChallenge: "x",
    codeChallengeMethod: "S256",
    scope: "threads.read threads.act",
    state: "s",
    resource: "",
  });
});

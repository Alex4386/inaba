import { Code, ConnectError, createClient } from "@connectrpc/connect";
import { createConnectTransport } from "@connectrpc/connect-web";
import { afterEach, describe, expect, it, vi } from "vitest";
import { AuthService } from "@/gen/inaba/v1/server_pb";
import { sessionInterceptor, setOnSessionEnded } from "./session";

// A client whose server answers every call with this status and body, as inaba-server's writeError does.
const answering = (status: number, code: string) =>
  createClient(
    AuthService,
    createConnectTransport({
      baseUrl: "http://inaba.test",
      interceptors: [sessionInterceptor],
      fetch: async () => new Response(JSON.stringify({ code, message: "sign in, or send an API token as a Bearer token" }), { status, headers: { "Content-Type": "application/json" } }),
    }),
  );

describe("sessionInterceptor", () => {
  afterEach(() => setOnSessionEnded(undefined));

  it("tells the app when the server no longer knows the session, and still fails the call", async () => {
    const ended = vi.fn();
    setOnSessionEnded(ended);
    const call = answering(401, "unauthenticated").whoAmI({});
    await expect(call).rejects.toSatisfy((e) => ConnectError.from(e).code === Code.Unauthenticated);
    expect(ended).toHaveBeenCalledTimes(1);
  });

  it("stays quiet for any other failure", async () => {
    const ended = vi.fn();
    setOnSessionEnded(ended);
    await expect(answering(403, "permission_denied").whoAmI({})).rejects.toThrow();
    await expect(answering(503, "unavailable").whoAmI({})).rejects.toThrow();
    expect(ended).not.toHaveBeenCalled();
  });

  it("does nothing while no one is signed in to hear it", async () => {
    await expect(answering(401, "unauthenticated").whoAmI({})).rejects.toThrow();
  });
});

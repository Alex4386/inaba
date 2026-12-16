import { describe, expect, it, vi } from "vitest";
import { channelFetch, closePeer } from "./api";

// api.ts makes the server's clients at its load, from the page's address.
vi.hoisted(
  () =>
    void Object.assign(globalThis, { location: new URL("http://localhost/") }),
);

// A direct connection with one data channel, closed as a browser closes it: no close on the channel.
function peer() {
  const dc = {
    binaryType: "",
    send() {},
    close() {},
  } as unknown as RTCDataChannel;
  const pc = {
    createDataChannel: () => dc,
    close() {},
  } as unknown as RTCPeerConnection;
  return { pc, dc };
}

describe("channelFetch", () => {
  it("fails a call still waiting for its answer when its connection is closed", async () => {
    const { pc, dc } = peer();
    const call = channelFetch(pc, "/x");
    dc.onopen!(new Event("open"));
    closePeer(pc);
    await expect(call).rejects.toThrow("closed before the host answered");
  });

  it("fails an answer still arriving when its connection is closed", async () => {
    const { pc, dc } = peer();
    const call = channelFetch(pc, "/x");
    dc.onmessage!(
      new MessageEvent("message", {
        data: new TextEncoder().encode("HTTP/1.0 200 OK\r\n\r\npart").buffer,
      }),
    );
    const res = await call;
    closePeer(pc);
    await expect(res.arrayBuffer()).rejects.toThrow(
      "closed before the host answered",
    );
  });
});

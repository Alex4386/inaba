import { Code, ConnectError, type Interceptor } from "@connectrpc/connect";

let onSessionEnded: (() => void) | undefined;

/** Who hears that a call found this browser signed out: the app, while someone is signed in. */
export function setOnSessionEnded(handler: (() => void) | undefined) {
  onSessionEnded = handler;
}

/** Whether a call failed because the server no longer knows this browser's session. */
export const sessionEnded = (error: unknown) => error instanceof ConnectError && error.code === Code.Unauthenticated;

/**
 * Tells the app when a call is refused for want of a session, as when it expired or was ended from
 * another device, so it goes back to sign in rather than keep polling and toasting on stale data.
 */
export const sessionInterceptor: Interceptor = (next) => async (req) => {
  try {
    return await next(req);
  } catch (e) {
    if (sessionEnded(ConnectError.from(e))) onSessionEnded?.();
    throw e;
  }
};

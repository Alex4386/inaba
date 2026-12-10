package browser

import (
	"strings"

	"github.com/go-rod/rod/lib/proto"

	inabav1 "github.com/Alex4386/inaba/gen/inaba/v1"
)

// Prompts the browser itself shows, which headless Chrome shows no one: each is caught in the page, one kind
// at a time, and shown as the page's dialog for whoever watches it to escape.

// passkeyDialog is a passkey request the browser would ask about: the page waits on it, forever, unseen.
const passkeyDialog = "passkey"

// nativeBinding is how a page tells the host a prompt opened or closed.
const nativeBinding = "inabaNative"

// nativeScript runs first in every document. It makes each passkey request abortable, tells the host how many
// wait, and cancels them all on __inabaCancelPasskeys(), as if the person had. Conditional (autofill) requests
// show nothing to wait on and are left alone.
const nativeScript = `(() => {
  const report = globalThis.` + nativeBinding + `;
  try { delete globalThis.` + nativeBinding + `; } catch {}
  const c = navigator.credentials;
  if (typeof report !== "function" || !c) return;
  const pending = new Set();
  const tell = () => report("` + passkeyDialog + `:" + pending.size);
  for (const name of ["get", "create"]) {
    const original = c[name].bind(c);
    c[name] = function (opts) {
      if (!opts || !opts.publicKey || opts.mediation === "conditional") return original(opts);
      const ac = new AbortController();
      const s = opts.signal;
      if (s) {
        if (s.aborted) ac.abort(s.reason);
        else s.addEventListener("abort", () => ac.abort(s.reason), { once: true });
      }
      pending.add(ac);
      tell();
      return original({ ...opts, signal: ac.signal }).finally(() => {
        pending.delete(ac);
        tell();
      });
    };
  }
  Object.defineProperty(window, "__inabaCancelPasskeys", {
    value: () => { for (const ac of pending) ac.abort(new DOMException("The operation was cancelled.", "NotAllowedError")); },
  });
  addEventListener("pagehide", () => { if (pending.size) { pending.clear(); tell(); } });
})()`

// follow catches the native prompts of every page the browser has or opens.
func (in *instance) follow() {
	b := in.browser
	// Pages opening, closing, going somewhere or retitled change the list WatchBrowser sends.
	go b.EachEvent(func(e *proto.TargetTargetCreated) {
		if e.TargetInfo.Type == proto.TargetTargetInfoTypePage {
			in.listed.ring()
			go in.native(e.TargetInfo.TargetID)
		}
	}, func(e *proto.TargetTargetInfoChanged) {
		if e.TargetInfo.Type == proto.TargetTargetInfoTypePage {
			in.listed.ring()
		}
	}, func(e *proto.TargetTargetDestroyed) {
		in.listed.ring()
		// Apart: closing its developer tools asks the browser, whose events are read here.
		go in.pageGone(string(e.TargetID))
	})()
	// Each page apart, after the start: one that never answers holds up neither the others nor the start.
	if pages, err := pageTargets(b); err == nil {
		for _, p := range pages {
			go in.native(p.TargetID)
		}
	}
}

// native sets one page up, once. A page opened by another (window.open) runs its first document before this;
// it is about:blank until it navigates, which the script then runs in.
// shortcut: the main frame's requests only are cancelled; a passkey asked from an iframe still hangs. Evaluate
// in each frame's context if a site needs it.
func (in *instance) native(id proto.TargetTargetID) {
	in.mu.Lock()
	if in.followed == nil {
		in.followed = map[proto.TargetTargetID]bool{}
	}
	seen := in.followed[id]
	in.followed[id] = true
	in.mu.Unlock()
	if seen {
		return
	}
	p, err := pageFrom(in.browser, id)
	if err != nil {
		return
	}
	key := string(id)
	go p.EachEvent(func(e *proto.RuntimeBindingCalled) {
		n, ok := strings.CutPrefix(e.Payload, passkeyDialog+":")
		if e.Name != nativeBinding || !ok {
			return
		}
		d := in.dialogOf(key)
		switch {
		case n == "0" && d != nil && d.Type == passkeyDialog:
			in.setDialog(key, nil)
		case n != "0" && d == nil:
			in.setDialog(key, &inabav1.PageDialog{Type: passkeyDialog})
		}
	}, func(e *proto.TargetTargetDestroyed) bool {
		if e.TargetID != id {
			return false
		}
		in.mu.Lock()
		delete(in.followed, id)
		in.mu.Unlock()
		in.setDialog(key, nil)
		return true
	})()
	_ = proto.RuntimeAddBinding{Name: nativeBinding}.Call(p.Timeout(cdpTimeout()))
	_, _ = proto.PageAddScriptToEvaluateOnNewDocument{Source: nativeScript}.Call(p.Timeout(cdpTimeout()))
}

// endDialog forgets the page's alert, confirm or prompt; a passkey request ends only when the page says so.
func (in *instance) endDialog(pageID string) {
	if d := in.dialogOf(pageID); d != nil && d.Type != passkeyDialog {
		in.setDialog(pageID, nil)
	}
}

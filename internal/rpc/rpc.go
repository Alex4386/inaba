// Package rpc mounts a connect server the way both inaba binaries serve it:
// Connect, gRPC and gRPC-Web by procedure name, plus the REST paths from the protos.
package rpc

import (
	"context"
	"net/http"
	"slices"
	"strings"

	"connectrpc.com/connect/v2"
	"connectrpc.com/connect/v2/connecthttp"
	"connectrpc.com/vanguard"
)

// Mount serves the server's procedures by name and at their REST paths from the protos,
// and the server streams given at their own GET paths, which the protos cannot hold.
func Mount(mux *http.ServeMux, server *connect.Server, streams ...Stream) error {
	connecthttp.Mount(mux, server, connecthttp.WithReadMaxBytes(MaxCallBytes))
	for _, s := range streams {
		mux.Handle(s.Pattern, serveStream(server, s))
	}
	return vanguard.Mount(mux, server, vanguard.WithMaxReadBytes(MaxCallBytes))
}

// MaxCallBytes is the most one call takes, over connect's and vanguard's 4 MiB: a message's images and the
// files of apps from before uploads (rules.MaxAttachmentBytes) with its text, and an upload's piece, fit in it.
const MaxCallBytes = 32 << 20

// PermissionsHeader is how inaba-server tells a host what the caller may do: a
// comma-separated list of permission names. The server sets it on every relayed
// request, replacing whatever the caller sent; the host enforces it.
const PermissionsHeader = "X-Inaba-Permissions"

// UserHeader is how inaba-server tells a host which account is calling: its id, or empty
// for a call with no account behind it, such as a webhook. Like PermissionsHeader, the
// server sets it on every relayed request, replacing whatever the caller sent.
const UserHeader = "X-Inaba-User"

// TokenHeader and TokenExpiresHeader are the caller's sign-in (its token id) and when it runs
// out (RFC 3339, empty for never), so a direct connection made with it ends with it. Set by
// inaba-server like UserHeader; an older server sends neither.
const (
	TokenHeader        = "X-Inaba-Token"
	TokenExpiresHeader = "X-Inaba-Token-Expires"
)

// AgentFromHeader is how inaba-server tells a host that a message comes from another thread's agent, through
// the agent tools' reach (AgentLinkService): an inaba.v1.AgentFrom, marshaled and base64-encoded. The server sets
// it on the calls it makes for those tools and deletes it from every request it relays; a host takes it only
// from the server, never from a direct connection.
const AgentFromHeader = "X-Inaba-Agent-From"

// HookTokenHeader is how inaba-server passes a webhook caller's Bearer token on to the
// host, whose relay drops Authorization. The server replaces whatever the caller sent.
const HookTokenHeader = "X-Inaba-Hook-Token"

// MaxHookBody is the largest webhook body: the server passes on no more, and the host
// takes no more.
const MaxHookBody = 1 << 20

// Permissions a host enforces, by the names inaba-server sends in PermissionsHeader.
const (
	// PermProjects lets its holder add, change and remove a host's projects.
	PermProjects = "projects"
	// PermThreadsAnywhere lets its holder start threads in any folder, outside the projects.
	PermThreadsAnywhere = "threads-anywhere"
	// PermAutomations lets its holder set up automations and their notifications.
	PermAutomations = "automations"
	// PermHostSettings lets its holder change a host's settings: its providers, modules,
	// MCP servers, browser and archive policy.
	PermHostSettings = "host-settings"
	// PermHousekeeping lets its holder clear what inaba leaves on a host's disk.
	PermHousekeeping = "housekeeping"
	// PermRestart lets its holder restart a host. The server sends it to the host's
	// owner and administrators, and on a shared host to those who may add shared
	// hosts; it is not one an administrator grants.
	PermRestart = "restart"
	// PermDriveAny lets its holder change a thread someone else drives, as it lets them take its
	// seat. The server sends it to administrators, and to a personal host's owner where the host's
	// settings let them; it is not one an administrator grants.
	PermDriveAny = "drive-any"
	// PermHosts is the old name for host settings and housekeeping together, sent too
	// so hosts that predate the split keep working.
	PermHosts = "hosts"
)

// HostPermissions are the permissions an account can be granted that a host enforces, which a
// member of a host holds there in full. Restarting is not among them: the server adds it from
// where the caller stands on the host.
var HostPermissions = []string{PermProjects, PermThreadsAnywhere, PermAutomations, PermHostSettings, PermHousekeeping}

type trustedKey struct{}

// Trusted marks a context as a call from the machine's own administrator: a local
// control socket, or code in the same process. Such calls skip permission checks.
func Trusted(ctx context.Context) context.Context {
	return context.WithValue(ctx, trustedKey{}, true)
}

// May fails unless the call is trusted or inaba-server said its caller holds the
// permission, in PermissionsHeader.
func May(ctx context.Context, permission string) error {
	if ctx.Value(trustedKey{}) != nil {
		return nil
	}
	if info, ok := connect.CallInfoForServerContext(ctx); ok {
		if slices.Contains(strings.Split(info.RequestHeader().Get(PermissionsHeader), ","), permission) {
			return nil
		}
	}
	return connect.NewError(connect.CodePermissionDenied, "an administrator has to allow your account to manage "+permission)
}

// Caller returns the calling account's id, as inaba-server said in UserHeader, and whether
// the call is trusted, in which case it acts for every account.
func Caller(ctx context.Context) (user string, trusted bool) {
	if ctx.Value(trustedKey{}) != nil {
		return "", true
	}
	if info, ok := connect.CallInfoForServerContext(ctx); ok {
		return info.RequestHeader().Get(UserHeader), false
	}
	return "", false
}

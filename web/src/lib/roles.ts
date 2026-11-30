import type { MessageKey, Translate } from "@/lib/i18n";

/** A caller's place on a host, by the names the server sends in Host.role and HostAccess.role (see server.proto). */
export const Role = { owner: "owner", manager: "manager", member: "member", everyone: "everyone" } as const;

/** What someone can be let into a host as, by an invite or by hand. */
export type GivenRole = typeof Role.member | typeof Role.manager;

const labels: Record<string, MessageKey> = {
  [Role.owner]: "hostAccess.owner",
  [Role.manager]: "hostAccess.manager",
  [Role.member]: "hostAccess.member",
  [Role.everyone]: "hostAccess.everyone",
};

/** What a place on a host is called; no place reads as none. */
export const roleLabel = (role: string): MessageKey => labels[role] ?? "hostAccess.none";

/** Whether a role is one given to someone, so it can be changed or taken away. */
export const isGiven = (role: string): role is GivenRole => role === Role.member || role === Role.manager;

/** The roles a picker gives someone on a host. */
export const givenRoles = (t: Translate) => [Role.member, Role.manager].map((value) => ({ value, label: t(labels[value]) }));

import type { Host } from "./types";

export function hostHasSavedAuth(
  host?: Pick<Host, "authMode" | "credentialID" | "hasPassword"> | null,
): boolean {
  return Boolean(
    host &&
      (host.authMode === "managed_key" || host.credentialID || host.hasPassword),
  );
}

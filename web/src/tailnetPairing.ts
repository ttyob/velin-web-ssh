export interface TailnetPairingInput {
  enabled: boolean;
  state: string;
  hostname: string;
  magicDnsSuffix: string;
  ingressAddress: string;
  fallbackURL?: string;
  controlURL?: string;
}

export function buildTailnetPairingURL(input: TailnetPairingInput): string {
  if (!input.enabled || input.state !== "Running") return "";
  const port = input.ingressAddress.match(/:(\d+)$/)?.[1] || "8377";
  const suffix = input.magicDnsSuffix.replace(/^\.+|\.+$/g, "");
  const hostname = input.hostname.trim().replace(/\.+$/g, "");
  let serverURL = input.fallbackURL?.trim() || "";
  if (hostname && suffix) {
    const fqdn = hostname.endsWith(`.${suffix}`) ? hostname : `${hostname}.${suffix}`;
    serverURL = `http://${fqdn}:${port}`;
  }
  if (!serverURL) return "";

  const params = new URLSearchParams({
    v: "1",
    url: serverURL,
    name: hostname || "Jeex Terminal",
    tailnet: "1",
    node: "jeex-android",
  });
  if (input.controlURL?.trim()) params.set("control", input.controlURL.trim());
  return `jeex://join?${params.toString()}`;
}

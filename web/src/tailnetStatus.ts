import type { TailscalePeer } from "./types";

export function tailnetRouteLabel(peer: TailscalePeer): string {
  return ({
    self: "本机",
    direct: "直连",
    derp: peer.relay ? `DERP 中转 · ${peer.relay}` : "DERP 中转",
    "peer-relay": "节点中转",
    idle: "已联机 · 空闲",
    waiting: "正在建链",
    offline: "离线",
  } as Record<string, string>)[peer.route] || "未知";
}

export function tailnetRouteTone(peer: TailscalePeer): "direct" | "relay" | "waiting" | "offline" {
  if (peer.route === "direct") return "direct";
  if (peer.route === "derp" || peer.route === "peer-relay") return "relay";
  if (peer.route === "offline") return "offline";
  return "waiting";
}

export function tailnetPeerDetail(peer: TailscalePeer): string {
  const traffic = peer.txBytes || peer.rxBytes
    ? `↑ ${formatBytes(peer.txBytes || 0)} · ↓ ${formatBytes(peer.rxBytes || 0)}`
    : "";
  return [
    peer.os,
    peer.ips?.[0],
    peer.user,
    traffic,
  ].filter(Boolean).join(" · ");
}

export function formatBytes(value: number): string {
  if (!Number.isFinite(value) || value <= 0) return "0 B";
  const units = ["B", "KiB", "MiB", "GiB", "TiB"];
  const index = Math.min(Math.floor(Math.log(value) / Math.log(1024)), units.length - 1);
  return `${(value / 1024 ** index).toFixed(index ? 1 : 0)} ${units[index]}`;
}

export function relativeTailnetTime(value: string | undefined, now = Date.now()): string {
  if (!value) return "";
  const time = Date.parse(value);
  if (!Number.isFinite(time)) return "";
  const seconds = Math.max(0, Math.floor((now - time) / 1000));
  if (seconds < 10) return "刚刚";
  if (seconds < 60) return `${seconds} 秒前`;
  if (seconds < 3600) return `${Math.floor(seconds / 60)} 分钟前`;
  if (seconds < 86400) return `${Math.floor(seconds / 3600)} 小时前`;
  return `${Math.floor(seconds / 86400)} 天前`;
}

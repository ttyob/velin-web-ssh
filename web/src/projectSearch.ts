import { apiResponse, json } from './api';
export type ProjectSearchHighlight = { query: string; caseSensitive: boolean; regex: boolean };
export type ProjectMatch = { path: string; line: number; column: number; text: string; start: number; end: number };
export type SearchEvent = { type: string; matches?: ProjectMatch[]; files?: number; total?: number; limited?: boolean; elapsedMs?: number; engine?: string; message?: string };

// Decoding must span network chunks, including partial UTF-8 characters/JSON lines.
export async function streamProjectSearch(url: string, input: unknown, signal: AbortSignal, receive: (event: SearchEvent) => void) {
  const response = await apiResponse(url, { method: 'POST', body: json(input), signal });
  if (!response.body) throw new Error('当前浏览器不支持流式搜索');
  const reader = response.body.getReader(), decoder = new TextDecoder();
  let pending = '', completed = false;
  const line = (value: string) => {
    if (!value.trim()) return;
    const event = JSON.parse(value) as SearchEvent;
    if (event.type === 'error') throw new Error(event.message || '远程搜索失败');
    if (event.type === 'done') completed = true;
    receive(event);
  };
  try {
    while (true) {
      const { value, done } = await reader.read();
      pending += decoder.decode(value, { stream: !done });
      let end: number;
      while ((end = pending.indexOf('\n')) >= 0) { line(pending.slice(0, end)); pending = pending.slice(end + 1); }
      if (done) break;
    }
    if (pending.trim()) line(pending);
    if (!completed) throw new Error('搜索连接已中断，当前仅显示已收到的结果，请重试');
  } finally { await reader.cancel().catch(() => undefined); reader.releaseLock(); }
}

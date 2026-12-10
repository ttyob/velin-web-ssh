import { csrfHeaders } from './api';

export interface ChatImage { id: string; name: string; mime: string }
export interface QuickMessage {
  id: string; role: 'user' | 'assistant'; content: string; reasoning: string;
  images: ChatImage[]; status: string; totalTokens: number;
}
export interface QuickConversation { id: string; title: string; createdAt: string; updatedAt: string; revision: number; model: string; reasoningEffort: string; messages: QuickMessage[] }
export interface QuickChatSummary { id: string; title: string; model: string; revision: number; messageCount: number; createdAt: string; updatedAt: string }
export interface QuickChatList { chats: QuickChatSummary[]; configured: boolean; defaultModel: string }
export interface QuickChatState { chat: QuickConversation; configured: boolean; defaultModel: string; busy: boolean }

export async function streamQuickChat(chatID: string, body: unknown, signal: AbortSignal, event: (name: string, value: any) => void) {
  const response = await fetch(`/api/ai/chats/${encodeURIComponent(chatID)}/stream`, {
    method: 'POST', credentials: 'same-origin', signal,
    headers: { 'Content-Type': 'application/json', ...await csrfHeaders() }, body: JSON.stringify(body),
  });
  if (!response.ok) {
    const error = await response.json().catch(() => ({}));
    throw new Error(error.message || `请求失败 (${response.status})`);
  }
  if (!response.body) throw new Error('浏览器不支持流式读取');
  const reader = response.body.getReader(); const decoder = new TextDecoder();
  let buffer = ''; let done = false;
  function consume() {
    let end: number;
    while ((end = buffer.indexOf('\n\n')) >= 0) {
      const block = buffer.slice(0, end); buffer = buffer.slice(end + 2);
      const lines = block.split('\n');
      const name = lines.find(line => line.startsWith('event:'))?.slice(6).trim() || 'message';
      const data = lines.filter(line => line.startsWith('data:')).map(line => line.slice(5).trimStart()).join('\n');
      if (data) { event(name, JSON.parse(data)); if (name === 'done') done = true; }
    }
  }
  try {
    while (true) {
      const next = await reader.read();
      buffer += decoder.decode(next.value, { stream: !next.done }).replace(/\r\n/g, '\n'); consume();
      if (next.done) break;
    }
    if (!done) throw new Error('连接中断，请刷新后重试');
  } finally { await reader.cancel().catch(() => {}); reader.releaseLock(); }
}

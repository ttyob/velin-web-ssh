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

const modelParenNote = /\s*[([（【][^)\]）】]*[)\]）】]/g;
const modelDateStamp = /(?:^|[\s._-])20\d{2}(?:[-.]?\d{2}){2}(?=$|[\s._-])/g;
const modelEffortSuffixes = ['ultra', 'xhigh', 'high', 'medium', 'low', 'max'];
const modelVendorWords = new Set(['gemini', 'claude', 'codex', 'openai', 'anthropic']);

function modelTitleToken(token: string): string {
  if (/^gpt$/i.test(token)) return 'GPT';
  if (/^ai$/i.test(token)) return 'AI';
  return token.charAt(0).toUpperCase() + token.slice(1);
}

function prettifyModelSlug(value: string): string {
  const slug = value.slice(value.lastIndexOf('/') + 1);
  const tokens = slug.split(/[-_\s]+/).filter(Boolean);
  if (!tokens.length) return value;
  const parts: string[] = [];
  let index = 0;
  while (index < tokens.length) {
    const token = tokens[index];
    if (/^\d+$/.test(token)) {
      const numbers = [token];
      let next = index + 1;
      while (next < tokens.length && /^\d+$/.test(tokens[next])) { numbers.push(tokens[next]); next += 1; }
      parts.push(numbers.join('.'));
      index = next;
      continue;
    }
    parts.push(modelTitleToken(token));
    index += 1;
  }
  if (parts.length >= 2 && parts[0] === 'GPT' && /^\d/.test(parts[1])) return `GPT-${parts.slice(1).join(' ')}`;
  return parts.join(' ');
}

function compactModelName(value: string): string {
  const slash = value.lastIndexOf('/');
  let name = (slash >= 0 ? value.slice(slash + 1) : value)
    .replace(modelParenNote, ' ')
    .replace(modelDateStamp, ' ')
    .replace(/\s+/g, ' ')
    .trim();
  let tokens = name.split(' ').filter(Boolean);
  if (tokens.length > 1) {
    const vendor = tokens[0].toLowerCase();
    const gptFamily = vendor === 'gpt' || vendor.startsWith('gpt-') || vendor.startsWith('gpt.');
    // Keep the vendor when generations stay visible, otherwise "Gemini 4 Neon" reads as "4 Neon".
    if (!gptFamily && modelVendorWords.has(vendor) && !/^\d/.test(tokens[1])) tokens = tokens.slice(1);
  }
  return tokens.join(' ') || name;
}

export function modelEffortSuffix(id: string): string {
  const lower = id.toLowerCase();
  return modelEffortSuffixes.find(level => lower.endsWith(`-${level}`)) || '';
}

export function modelCompactLabel(id: string): string {
  const trimmed = id.trim();
  if (!trimmed) return '';
  const effort = modelEffortSuffix(trimmed);
  const base = effort ? trimmed.slice(0, -(effort.length + 1)) : trimmed;
  const label = compactModelName(prettifyModelSlug(base));
  return effort ? `${label} · ${effort}` : label;
}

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
